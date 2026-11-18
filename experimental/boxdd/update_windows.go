//go:build windows

package main

import (
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (d *Daemon) installUpdate(identity peerIdentity, installerPath string) (*InstallUpdateResponse, error) {
	platform, supported := d.platform.(*windowsPlatformInterface)
	if !supported {
		return nil, status.Error(codes.Unimplemented, "the owning application manages desktop core updates")
	}
	result, err := platform.InstallUpdate(installerPath, identity.SessionID, platform.daemonSigner)
	if err != nil {
		return nil, err
	}
	return &InstallUpdateResponse{Result: InstallUpdateResult(result)}, nil
}
