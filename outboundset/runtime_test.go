package outboundset_test

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-box/outboundset"
	"github.com/sagernet/sing-box/protocol/direct"
	"github.com/sagernet/sing-box/protocol/group"
	"github.com/sagernet/sing/common/json"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/service"

	"github.com/stretchr/testify/require"
)

func finishHTTPRequest(t *testing.T, conn net.Conn, target *httptest.Server) {
	t.Helper()
	defer conn.Close()
	require.NoError(t, conn.SetDeadline(time.Now().Add(5*time.Second)))
	_, err := fmt.Fprintf(conn, "GET / HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", target.Listener.Addr())
	require.NoError(t, err)
	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	require.NoError(t, err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, "ok", string(body))
}

func TestRuntimeUpdateAndConnectionDrain(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") }))
	defer target.Close()
	exitA, requestsA := startHTTPProxy(t)
	exitB, requestsB := startHTTPProxy(t)
	var content atomic.Value
	document := func(definitions ...string) string {
		result := `{"version":1,"outbounds":[`
		for i, definition := range definitions {
			if i > 0 {
				result += ","
			}
			result += definition
		}
		return result + `]}`
	}
	content.Store(document(proxyDefinition("one", exitA), proxyDefinition("two", exitB)))
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, content.Load().(string)) }))
	defer source.Close()
	cache := filepath.Join(t.TempDir(), "cache.db")
	ctx, options := parse(t, fmt.Sprintf(`{
  "log":{"disabled":true}, "dns":{"servers":[{"type":"hosts","tag":"hosts"}]},
  "outbound_set":[{"type":"remote","tag":"set","url":%q,"format":"source"}],
  "outbounds":[
   {"type":"selector","tag":"select","outbound_set":"set","default":"set/one"},
   {"type":"urltest","tag":"auto","outbound_set":"set","url":%q},
   {"type":"http","tag":"static","server":"127.0.0.1","server_port":8080,"detour":"set/one"}
  ],
  "experimental":{"cache_file":{"enabled":true,"path":%q}}
 }`, source.URL, target.URL, cache))
	instance, err := box.New(box.Options{Context: ctx, Options: options})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, instance.Close()) })
	require.NoError(t, instance.PreStart())
	manager := service.PtrFromContext[outboundset.Manager](ctx)
	raw, _ := instance.Outbound().Outbound("select")
	selector := raw.(*group.Selector)
	raw, _ = instance.Outbound().Outbound("auto")
	auto := raw.(*group.URLTest)
	originalHandle, _ := instance.Outbound().Outbound("set/one")
	held, err := originalHandle.DialContext(context.Background(), "tcp", M.ParseSocksaddr(target.Listener.Addr().String()))
	require.NoError(t, err)
	defer held.Close()
	expectProxyDestination(t, requestsA, target.Listener.Addr().String())
	require.True(t, selector.SelectOutbound("set/two"))
	content.Store(document(proxyDefinition("three", exitA), proxyDefinition("one", exitB)))
	require.NoError(t, manager.Refresh(context.Background(), "set"))
	require.Equal(t, []string{"set/three", "set/one"}, selector.All())
	require.Equal(t, selector.All(), auto.All())
	require.Equal(t, "set/one", selector.Selected("tcp").Tag(), "removed selection falls back to default")
	_, exists := instance.Outbound().Outbound("set/two")
	require.False(t, exists)
	newHandle, _ := instance.Outbound().Outbound("set/one")
	require.Same(t, originalHandle, newHandle)
	finishHTTPRequest(t, held, target)
	conn, err := originalHandle.DialContext(context.Background(), "tcp", M.ParseSocksaddr(target.Listener.Addr().String()))
	require.NoError(t, err)
	expectProxyDestination(t, requestsB, target.Listener.Addr().String())
	finishHTTPRequest(t, conn, target)
	paths, err := filepath.Glob(cache + ".outbound-set/*.json")
	require.NoError(t, err)
	require.Len(t, paths, 1)
	saved, err := os.ReadFile(paths[0])
	require.NoError(t, err)
	for _, invalid := range []string{
		`{"version":1,"outbounds":[]}`,
		document(proxyDefinition("three", exitA)), // set/one is a static detour.
		document(`{"type":"direct","tag":"one","detour":"static"}`),
		document(`{"type":"direct","tag":"one","detour":"set/three"}`, proxyDefinition("three", exitA)),
	} {
		content.Store(invalid)
		require.Error(t, manager.Refresh(context.Background(), "set"))
		require.Equal(t, []string{"set/three", "set/one"}, selector.All())
		after, err := os.ReadFile(paths[0])
		require.NoError(t, err)
		require.Equal(t, saved, after)
	}
	require.True(t, selector.SelectOutbound("set/three"))
	content.Store(document(proxyDefinition("one", exitB), proxyDefinition("three", exitA)))
	require.NoError(t, manager.Refresh(context.Background(), "set"))
	require.Equal(t, "set/three", selector.Selected("tcp").Tag())
}

type peerOutbound struct {
	adapter.Outbound
	tag string
}

func (p *peerOutbound) Tag() string { return p.tag }

func (p *peerOutbound) DeriveOutbound(parameters json.RawMessage) (adapter.Outbound, error) {
	var ref struct {
		Peer string `json:"peer"`
	}
	if err := json.Unmarshal(parameters, &ref); err != nil {
		return nil, err
	}
	return &peerOutbound{p.Outbound, p.tag + "[peer=" + ref.Peer + "]"}, nil
}

func TestParameterizedSetRefresh(t *testing.T) {
	ctx := include.Context(context.Background())
	registry := service.FromContext[adapter.OutboundRegistry](ctx).(*outbound.Registry)
	outbound.Register(registry, "test-peer", func(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options option.DirectOutboundOptions) (adapter.Outbound, error) {
		base, err := direct.NewOutbound(ctx, router, logger, tag, options)
		return &peerOutbound{base, tag}, err
	})
	var name atomic.Value
	name.Store("node-0")
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"version":1,"outbounds":[{"type":"direct","tag":%q}]}`, name.Load())
	}))
	defer source.Close()
	options, err := json.UnmarshalExtendedContext[option.Options](ctx, []byte(fmt.Sprintf(`{
        "log":{"disabled":true},"dns":{"servers":[{"type":"hosts","tag":"hosts"}]},
        "outbound_set":[{"type":"remote","tag":"set","url":%q,"format":"source","http_client":{"detour":{"tag":"set/wg","peer":"download"}}}],
        "outbounds":[{"type":"test-peer","tag":"set/wg"},{"type":"selector","tag":"group","outbound_set":"set",
            "outbounds":[{"tag":"set/wg","peer":"a"},{"tag":"set/wg","peer":"b"}],"default":{"tag":"set/wg","peer":"b"}},
          {"type":"loadbalance","tag":"balance","outbound_set":"set",
            "outbounds":[{"tag":"set/wg","peer":"a"},{"tag":"set/wg","peer":"b"}]}],
        "route":{"final":{"tag":"set/wg","peer":"a"}}
    }`, source.URL)))
	require.NoError(t, err)
	selectorOptions := options.Outbounds[1].Options.(*option.SelectorOutboundOptions)
	validDefault := selectorOptions.Default
	selectorOptions.Default.Parameters = json.RawMessage(`{"peer":"other"}`)
	_, err = box.New(box.Options{Context: service.ExtendContext(ctx), Options: options})
	require.ErrorContains(t, err, "default outbound is not a member")
	selectorOptions.Default = validDefault

	instance, err := box.New(box.Options{Context: ctx, Options: options})
	require.NoError(t, err)
	defer instance.Close()
	require.NoError(t, instance.PreStart())
	balance, _ := instance.Outbound().Outbound("balance")
	require.Equal(t, []string{"set/wg[peer=a]", "set/wg[peer=b]", "set/node-0"}, balance.(adapter.OutboundGroup).All())
	name.Store("node-1")
	manager := service.PtrFromContext[outboundset.Manager](ctx)
	require.NoError(t, manager.Refresh(ctx, "set"))
	require.Equal(t, []string{"set/wg[peer=a]", "set/wg[peer=b]", "set/node-1"}, balance.(adapter.OutboundGroup).All())
	raw, _ := instance.Outbound().Outbound("group")
	selector := raw.(*group.Selector)
	require.Equal(t, []string{"set/wg[peer=a]", "set/wg[peer=b]", "set/node-1"}, selector.All())
	require.Equal(t, "set/wg[peer=b]", selector.Selected("tcp").Tag())
	require.Equal(t, "set/wg[peer=a]", instance.Outbound().Default().Tag())
	node, _ := instance.Outbound().Outbound("set/node-1")
	require.True(t, node.(adapter.IPOnlyOutbound).IPOnly(&adapter.InboundContext{Network: "tcp"}))

	defaultOutbound := instance.Outbound().Default()
	name.Store("wg[peer=a]")
	require.ErrorContains(t, manager.Refresh(ctx, "set"), "set/wg[peer=a]")
	require.Same(t, defaultOutbound, instance.Outbound().Default())
	require.Equal(t, []string{"set/wg[peer=a]", "set/wg[peer=b]", "set/node-1"}, selector.All())
}

func TestOutboundSetHTTPClientBootstrap(t *testing.T) {
	downloadRelay, requests := startHTTPProxy(t)
	var downloads atomic.Int32
	source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer subscription" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		downloads.Add(1)
		fmt.Fprint(w, document)
	}))
	defer source.Close()
	for _, mode := range []string{"inline", "named", "default"} {
		t.Run(mode, func(t *testing.T) {
			client := `{"version":1,"detour":"download","headers":{"Authorization":"Bearer subscription"},"tls":{"enabled":true,"insecure":true}}`
			definitions := ""
			if mode != "inline" {
				definitions = `"http_clients":[{"tag":"subscription","version":1,"detour":"download","headers":{"Authorization":"Bearer subscription"},"tls":{"enabled":true,"insecure":true}}],`
				client = `"subscription"`
				if mode == "default" {
					client = "null"
				}
			}
			ctx, options := parse(t, fmt.Sprintf(`{
    "log":{"disabled":true},"dns":{"servers":[{"type":"hosts","tag":"hosts"}]},%s
    "outbound_set":[{"type":"remote","tag":"set","url":%q,"format":"source","http_client":%s}],
    "outbounds":[{"type":"selector","tag":"select","outbound_set":"set"},%s]
   }`, definitions, source.URL, client, proxyDefinition("download", downloadRelay)))
			instance, err := box.New(box.Options{Context: ctx, Options: options})
			require.NoError(t, err)
			defer instance.Close()
			expectProxyDestination(t, requests, source.Listener.Addr().String())
			require.NoError(t, instance.PreStart())
			require.NoError(t, service.PtrFromContext[outboundset.Manager](ctx).Refresh(context.Background(), "set"))
			expectProxyDestination(t, requests, source.Listener.Addr().String())
		})
	}
	require.EqualValues(t, 6, downloads.Load())
}

func TestOutboundSetBootstrapFromLaterInlineSet(t *testing.T) {
	relay, requests := startHTTPProxy(t)
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, document) }))
	defer source.Close()
	ctx, options := parse(t, fmt.Sprintf(`{
		"log":{"disabled":true},"dns":{"servers":[{"type":"hosts","tag":"hosts"}]},
		"outbound_set":[
			{"type":"remote","tag":"remote","url":%q,"format":"source","http_client":{"version":1,"detour":"bootstrap"}},
			{"tag":"local","outbounds":[%s]}
		],
		"outbounds":[{"type":"selector","tag":"select","outbound_set":"remote"},{"type":"selector","tag":"bootstrap","outbound_set":"local"}]
	}`, source.URL, proxyDefinition("relay", relay)))
	instance, err := box.New(box.Options{Context: ctx, Options: options})
	require.NoError(t, err)
	defer instance.Close()
	expectProxyDestination(t, requests, source.Listener.Addr().String())
	require.NoError(t, instance.PreStart())
}

func TestOutboundSetBootstrapCycleAndInitialPath(t *testing.T) {
	relay, requests := startHTTPProxy(t)
	var downloads atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		downloads.Add(1)
		fmt.Fprintf(w, `{"version":1,"outbounds":[%s]}`, proxyDefinition("node", relay))
	}))
	defer source.Close()
	config := fmt.Sprintf(`{
  "log":{"disabled":true},"dns":{"servers":[{"type":"hosts","tag":"hosts"}]},
  "outbound_set":[{"type":"remote","tag":"set","url":%q,"format":"source","http_client":{"version":1,"detour":"select"}}],
  "outbounds":[{"type":"selector","tag":"select","outbound_set":"set"}]
 }`, source.URL)
	ctx, options := parse(t, config)
	_, err := box.New(box.Options{Context: ctx, Options: options})
	require.ErrorContains(t, err, "provide cache or initial_path")
	require.Zero(t, downloads.Load())
	path := filepath.Join(t.TempDir(), "initial.json")
	require.NoError(t, os.WriteFile(path, []byte(fmt.Sprintf(`{"version":1,"outbounds":[%s]}`, proxyDefinition("node", relay))), 0o600))
	ctx, options = parse(t, config)
	options.OutboundSet[0].RemoteOptions.InitialPath = path
	instance, err := box.New(box.Options{Context: ctx, Options: options})
	require.NoError(t, err)
	defer instance.Close()
	require.Zero(t, downloads.Load(), "initial_path avoids the bootstrap download")
	require.NoError(t, instance.PreStart())
	require.NoError(t, service.PtrFromContext[outboundset.Manager](ctx).Refresh(context.Background(), "set"))
	expectProxyDestination(t, requests, source.Listener.Addr().String())
	require.EqualValues(t, 1, downloads.Load())
}

func TestOutboundSetPeriodicRefresh(t *testing.T) {
	var content atomic.Value
	content.Store(document)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, content.Load().(string)) }))
	defer server.Close()
	ctx, options := parse(t, fmt.Sprintf(`{
  "log":{"disabled":true},"dns":{"servers":[{"type":"hosts","tag":"hosts"}]},
  "outbound_set":[{"type":"remote","tag":"set","url":%q,"format":"source","update_interval":"20ms"}],
  "outbounds":[{"type":"selector","tag":"select","outbound_set":"set","default":"set/node"}]
 }`, server.URL))
	instance, err := box.New(box.Options{Context: ctx, Options: options})
	require.NoError(t, err)
	defer instance.Close()
	require.NoError(t, instance.Start())
	raw, _ := instance.Outbound().Outbound("select")
	selector := raw.(*group.Selector)
	content.Store(`{"version":1,"outbounds":[{"type":"direct","tag":"new"}]}`)
	require.Eventually(t, func() bool { return selector.Selected("tcp").Tag() == "set/new" }, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, []string{"set/new"}, selector.All())
}

func TestConcurrentSetMembership(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer target.Close()
	var version atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"version":1,"outbounds":[{"type":"direct","tag":"node-%d"}]}`, version.Load())
	}))
	defer source.Close()
	ctx, options := parse(t, fmt.Sprintf(`{
  "log":{"disabled":true},"dns":{"servers":[{"type":"hosts","tag":"hosts"}]},
  "outbound_set":[{"type":"remote","tag":"set","url":%q,"format":"source"}],
  "outbounds":[{"type":"selector","tag":"select","outbound_set":"set"},{"type":"urltest","tag":"auto","outbound_set":"set","url":%q}]
 }`, source.URL, target.URL))
	instance, err := box.New(box.Options{Context: ctx, Options: options})
	require.NoError(t, err)
	defer instance.Close()
	require.NoError(t, instance.Start())
	raw, _ := instance.Outbound().Outbound("select")
	selector := raw.(*group.Selector)
	raw, _ = instance.Outbound().Outbound("auto")
	auto := raw.(*group.URLTest)
	var workers sync.WaitGroup
	stop := make(chan struct{})
	for _, group := range []adapter.OutboundGroup{selector, auto} {
		workers.Add(1)
		go func(group adapter.OutboundGroup) {
			defer workers.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				_ = group.All()
				_ = group.Selected("tcp")
				_ = group.Selected("udp")
				if group == selector {
					selector.SelectOutbound("set/node-0")
				} else {
					auto.URLTest(context.Background())
				}
			}
		}(group)
	}
	defer func() { close(stop); workers.Wait() }()
	manager := service.PtrFromContext[outboundset.Manager](ctx)
	for i := int32(1); i <= 10; i++ {
		version.Store(i)
		require.NoError(t, manager.Refresh(context.Background(), "set"))
	}
}

func TestCloseCancelsOutboundSetRefresh(t *testing.T) {
	var block atomic.Bool
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if block.Load() {
			once.Do(func() { close(started) })
			select {
			case <-r.Context().Done():
			case <-release:
			}
			return
		}
		fmt.Fprint(w, document)
	}))
	defer server.Close()
	defer close(release)
	ctx, options := parse(t, fmt.Sprintf(`{
  "log":{"disabled":true},"dns":{"servers":[{"type":"hosts","tag":"hosts"}]},
  "outbound_set":[{"type":"remote","tag":"set","url":%q,"format":"source"}],
  "outbounds":[{"type":"selector","tag":"select","outbound_set":"set"}]
 }`, server.URL))
	instance, err := box.New(box.Options{Context: ctx, Options: options})
	require.NoError(t, err)
	require.NoError(t, instance.PreStart())
	block.Store(true)
	refreshed := make(chan error, 1)
	go func() {
		refreshed <- service.PtrFromContext[outboundset.Manager](ctx).Refresh(context.Background(), "set")
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("refresh did not start")
	}
	closed := make(chan error, 1)
	go func() { closed <- instance.Close() }()
	select {
	case err := <-closed:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("close did not cancel the active download")
	}
	require.Error(t, <-refreshed)
	require.ErrorIs(t, service.PtrFromContext[outboundset.Manager](ctx).Refresh(context.Background(), "set"), os.ErrClosed)
}

func TestLoadBalanceRuntimeRefresh(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") }))
	defer target.Close()
	exitA, requestsA := startHTTPProxy(t)
	exitB, requestsB := startHTTPProxy(t)
	var content atomic.Value
	content.Store(`{"version":1,"outbounds":[` + proxyDefinition("one", exitA) + `,` + proxyDefinition("two", exitB) + `]}`)
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, content.Load().(string)) }))
	defer source.Close()
	ctx, options := parse(t, fmt.Sprintf(`{
 "log":{"disabled":true},"dns":{"servers":[{"type":"hosts","tag":"hosts"}]},
 "outbound_set":[{"type":"remote","tag":"set","url":%q,"format":"source"}],
 "outbounds":[
 {"type":"selector","tag":"select","outbounds":["balance"]},
 {"type":"urltest","tag":"auto","outbounds":["balance"],"url":%q},
 {"type":"loadbalance","tag":"balance","strategy":"round_robin","outbound_set":"set","url":%q},
 {"type":"loadbalance","tag":"outer","outbounds":["select"],"url":%q}
 ]}`, source.URL, target.URL, target.URL, target.URL))
	instance, err := box.New(box.Options{Context: ctx, Options: options})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, instance.Close()) })
	require.NoError(t, instance.PreStart())
	raw, _ := instance.Outbound().Outbound("balance")
	balance := raw.(*group.LoadBalance)
	selector, _ := instance.Outbound().Outbound("select")
	destination := M.ParseSocksaddr(target.Listener.Addr().String())
	// A nested selector delegates each dial to the balancer. The first connection
	// stays on exit A even after its member is replaced by exit B.
	held, err := selector.DialContext(context.Background(), "tcp", destination)
	require.NoError(t, err)
	defer held.Close()
	expectProxyDestination(t, requestsA, destination.String())
	conn, err := selector.DialContext(context.Background(), "tcp", destination)
	require.NoError(t, err)
	expectProxyDestination(t, requestsB, destination.String())
	finishHTTPRequest(t, conn, target)
	_, err = balance.URLTest(context.Background())
	require.NoError(t, err)
	expectProxyDestination(t, requestsA, destination.String())
	expectProxyDestination(t, requestsB, destination.String())
	outerRaw, _ := instance.Outbound().Outbound("outer")
	outer := outerRaw.(*group.LoadBalance)
	_, err = outer.URLTest(context.Background())
	require.NoError(t, err)
	expectProxyDestination(t, requestsA, destination.String())
	require.Equal(t, "healthy", outer.Health()["select"].Status)
	unchanged := balance.Health()["set/two"]
	require.Equal(t, "healthy", unchanged.Status)
	content.Store(`{"version":1,"outbounds":[` + proxyDefinition("two", exitB) + `,` + proxyDefinition("one", exitB) + `]}`)
	manager := service.PtrFromContext[outboundset.Manager](ctx)
	require.NoError(t, manager.Refresh(context.Background(), "set"))
	require.Equal(t, []string{"set/two", "set/one"}, balance.All())
	require.Equal(t, unchanged, balance.Health()["set/two"])
	require.Equal(t, "unknown", balance.Health()["set/one"].Status)
	require.Equal(t, "unknown", outer.Health()["select"].Status, "changes below nested groups must invalidate their health")
	finishHTTPRequest(t, held, target)
	for range 2 {
		conn, err = balance.DialContext(context.Background(), "tcp", destination)
		require.NoError(t, err)
		expectProxyDestination(t, requestsB, destination.String())
		finishHTTPRequest(t, conn, target)
	}
	auto, _ := instance.Outbound().Outbound("auto")
	result, err := auto.(*group.URLTest).URLTest(context.Background())
	require.NoError(t, err)
	require.Contains(t, result, "balance")
	expectProxyDestination(t, requestsB, destination.String())
	_, err = outer.URLTest(context.Background())
	require.NoError(t, err)
	expectProxyDestination(t, requestsB, destination.String())
	require.Equal(t, "healthy", outer.Health()["select"].Status)
	content.Store(`{"version":1,"outbounds":[` + proxyDefinition("two", exitB) + `]}`)
	require.NoError(t, manager.Refresh(context.Background(), "set"))
	require.Equal(t, "unknown", outer.Health()["select"].Status, "removal must propagate through the previous dependency graph")
}
