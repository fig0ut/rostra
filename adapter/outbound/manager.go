package outbound

import (
	"context"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common"
	E "github.com/sagernet/sing/common/exceptions"
)

var _ adapter.OutboundManager = (*Manager)(nil)

type Manager struct {
	registry         adapter.OutboundRegistry
	endpoint         adapter.EndpointManager
	defaultReference option.OutboundReference
	references       map[referenceKey]*referenceBinding
	pending          []*referenceBinding
	access           sync.RWMutex
	outbounds        []adapter.Outbound
	outboundByTag    map[string]adapter.Outbound
	defaultOutbound  adapter.Outbound
	sortedOutbounds  []adapter.Outbound
}

func NewManager(registry adapter.OutboundRegistry, endpoint adapter.EndpointManager, defaultReference option.OutboundReference) *Manager {
	return &Manager{
		registry:         registry,
		endpoint:         endpoint,
		defaultReference: defaultReference,
		references:       make(map[referenceKey]*referenceBinding),
		outboundByTag:    make(map[string]adapter.Outbound),
	}
}

func (m *Manager) Initialize(defaultOutboundFallback func() (adapter.Outbound, error)) error {
	m.access.Lock()
	defer m.access.Unlock()
	defaultTag := m.defaultReference.Tag
	if len(m.defaultReference.Parameters) > 0 {
		m.registerReference(m.defaultReference, &defaultTag)
	}
	if defaultTag == "" && m.defaultOutbound == nil {
		directOutbound, err := defaultOutboundFallback()
		if err != nil {
			return E.Cause(err, "create direct outbound for fallback")
		}
		m.outbounds = append(m.outbounds, directOutbound)
		m.outboundByTag[directOutbound.Tag()] = directOutbound
		m.defaultOutbound = directOutbound
	}
	if len(m.pending) > 0 {
		err := m.resolveReferences()
		if err != nil {
			return err
		}
	}
	if defaultTag != "" && m.defaultOutbound == nil {
		defaultOutbound, loaded := m.lookup(defaultTag)
		if !loaded {
			return E.New("default outbound not found: ", defaultTag)
		}
		m.defaultOutbound = defaultOutbound
	}
	sortedOutbounds, err := sortOutbounds(slices.Concat(m.outbounds, common.Map(m.endpoint.Endpoints(), func(it adapter.Endpoint) adapter.Outbound { return it })))
	if err != nil {
		return err
	}
	m.sortedOutbounds = sortedOutbounds
	return nil
}

func (m *Manager) Start(stage adapter.StartStage, scope *adapter.Scope) error {
	m.access.RLock()
	sortedOutbounds := m.sortedOutbounds
	m.access.RUnlock()
	for _, outbound := range sortedOutbounds {
		if endpoint, isEndpoint := outbound.(adapter.Endpoint); isEndpoint {
			if stage == adapter.StartStateStart {
				err := m.endpoint.StartEndpoint(endpoint)
				if err != nil {
					return err
				}
			}
			continue
		}
		lifecycle, isLifecycle := outbound.(adapter.Lifecycle)
		if !isLifecycle {
			continue
		}
		name := "outbound/" + outbound.Type() + "[" + outbound.Tag() + "]"
		err := scope.Start(name, lifecycle, stage)
		if err != nil {
			return err
		}
	}
	return nil
}

func sortOutbounds(outbounds []adapter.Outbound) ([]adapter.Outbound, error) {
	sortedOutbounds := make([]adapter.Outbound, 0, len(outbounds))
	sorted := make(map[string]bool)
	for {
		canContinue := false
	sortOne:
		for _, outboundToSort := range outbounds {
			outboundTag := outboundToSort.Tag()
			if sorted[outboundTag] {
				continue
			}
			dependencies := outboundToSort.Dependencies()
			for _, dependency := range dependencies {
				if !sorted[dependency] {
					continue sortOne
				}
			}
			sorted[outboundTag] = true
			canContinue = true
			sortedOutbounds = append(sortedOutbounds, outboundToSort)
		}
		if len(sorted) == len(outbounds) {
			break
		}
		if canContinue {
			continue
		}
		currentOutbound := common.Find(outbounds, func(it adapter.Outbound) bool {
			return !sorted[it.Tag()]
		})
		var lintOutbound func(oTree []string, oCurrent adapter.Outbound) error
		lintOutbound = func(oTree []string, oCurrent adapter.Outbound) error {
			problemOutboundTag := common.Find(oCurrent.Dependencies(), func(it string) bool {
				return !sorted[it]
			})
			if common.Contains(oTree, problemOutboundTag) {
				return E.New("circular outbound dependency: ", strings.Join(oTree, " -> "), " -> ", problemOutboundTag)
			}
			problemOutbound := common.Find(outbounds, func(it adapter.Outbound) bool {
				return it.Tag() == problemOutboundTag
			})
			if problemOutbound == nil {
				return E.New("dependency[", problemOutboundTag, "] not found for outbound[", oCurrent.Tag(), "]")
			}
			return lintOutbound(append(oTree, problemOutboundTag), problemOutbound)
		}
		return nil, lintOutbound([]string{currentOutbound.Tag()}, currentOutbound)
	}
	return sortedOutbounds, nil
}

func (m *Manager) Outbounds() []adapter.Outbound {
	m.access.RLock()
	defer m.access.RUnlock()
	return slices.Clone(m.outbounds)
}

// Publish installs a prevalidated batch without closing the old instances.
// Their owner is responsible for draining and closing them. The callback must
// not look up outbounds through this manager.
func (m *Manager) Publish(replacements []adapter.Outbound, removed []string, commit func()) {
	m.access.Lock()
	defer m.access.Unlock()
	byTag := make(map[string]adapter.Outbound, len(m.outboundByTag)+len(replacements))
	maps.Copy(byTag, m.outboundByTag)
	for _, tag := range removed {
		delete(byTag, tag)
	}
	for _, value := range replacements {
		byTag[value.Tag()] = value
	}
	var outbounds []adapter.Outbound
	seen := make(map[string]bool)
	for _, value := range append(slices.Clone(m.outbounds), replacements...) {
		if replacement, found := byTag[value.Tag()]; found && !seen[value.Tag()] {
			outbounds = append(outbounds, replacement)
			seen[value.Tag()] = true
		}
	}
	if commit != nil {
		commit()
	}
	m.outbounds, m.outboundByTag = outbounds, byTag
	if m.defaultOutbound != nil {
		if value, found := byTag[m.defaultOutbound.Tag()]; found {
			m.defaultOutbound = value
		}
	}
}

func (m *Manager) Outbound(tag string) (adapter.Outbound, bool) {
	m.access.RLock()
	defer m.access.RUnlock()
	return m.lookup(tag)
}

func (m *Manager) lookup(tag string) (adapter.Outbound, bool) {
	if outbound, found := m.outboundByTag[tag]; found {
		return outbound, true
	}
	return m.endpoint.Get(tag)
}

func (m *Manager) Default() adapter.Outbound {
	m.access.RLock()
	defer m.access.RUnlock()
	return m.defaultOutbound
}

func (m *Manager) Create(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, inboundType string, options any) error {
	if tag == "" {
		return os.ErrInvalid
	}
	outbound, err := m.registry.CreateOutbound(ctx, router, logger, tag, inboundType, options)
	if err != nil {
		return err
	}
	m.access.Lock()
	defer m.access.Unlock()
	_, loaded := m.outboundByTag[tag]
	if loaded {
		return E.New("duplicate outbound tag: ", tag)
	}
	m.outbounds = append(m.outbounds, outbound)
	m.outboundByTag[tag] = outbound
	if len(m.defaultReference.Parameters) == 0 && (tag == m.defaultReference.Tag || m.defaultReference.Tag == "" && m.defaultOutbound == nil) {
		m.defaultOutbound = outbound
	}
	return nil
}
