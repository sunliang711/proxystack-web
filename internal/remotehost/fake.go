package remotehost

import (
	"context"
	"sync"

	"proxystack-web/internal/sshutil"
	"proxystack-web/internal/xrayapi"
)

// Fake 是供单元测试与开发环境使用的内存远端主机客户端。
type Fake struct {
	mu            sync.Mutex
	InspectResult *InspectResult
	InspectErr    error
	ApplyErr      error
	ClientErr     error
	StatsErr      error
	Stats         map[string][]xrayapi.Stat
	Calls         []string
	AppliedSpecs  []NodeSpec
	AddedClients  []ClientEntry
	RemovedEmails []string
}

func (f *Fake) Inspect(_ context.Context, _ sshutil.Identity, endpoint sshutil.Endpoint) (*InspectResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "inspect:"+endpoint.SSHHost)
	if f.InspectErr != nil {
		return nil, f.InspectErr
	}
	if f.InspectResult != nil {
		return f.InspectResult, nil
	}
	return &InspectResult{
		OS:             "linux",
		Arch:           "x86_64",
		Sudo:           true,
		XrayInstalled:  true,
		XrayVersion:    "Xray 25.6.8",
		NginxInstalled: true,
		NginxActive:    true,
		Instances:      []DiscoveredInstance{},
		LegacyTrafficTimers: []string{},
	}, nil
}

func (f *Fake) DisableLegacyTrafficTimers(_ context.Context, _ sshutil.Identity, endpoint sshutil.Endpoint) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "disable-timers:"+endpoint.SSHHost)
	return nil, nil
}

func (f *Fake) ApplyNode(_ context.Context, _ sshutil.Identity, endpoint sshutil.Endpoint, spec NodeSpec, logf Logf) (*ApplyResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "apply:"+endpoint.SSHHost+":"+spec.Protocol)
	if f.ApplyErr != nil {
		return nil, f.ApplyErr
	}
	f.AppliedSpecs = append(f.AppliedSpecs, spec)
	logf.log("Fake applied %s on %s", spec.Protocol, endpoint.SSHHost)
	return &ApplyResult{
		ServiceName:   ServiceNameFor(spec.Protocol),
		ConfigPath:    XrayConfigDir + "/" + ServiceNameFor(spec.Protocol) + ".json",
		RestartedXray: true,
	}, nil
}

func (f *Fake) AddClient(_ context.Context, _ sshutil.Identity, endpoint sshutil.Endpoint, spec NodeSpec, client ClientEntry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "add-client:"+endpoint.SSHHost+":"+client.Email)
	if f.ClientErr != nil {
		return f.ClientErr
	}
	f.AddedClients = append(f.AddedClients, client)
	return nil
}

func (f *Fake) RemoveClient(_ context.Context, _ sshutil.Identity, endpoint sshutil.Endpoint, spec NodeSpec, email string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "remove-client:"+endpoint.SSHHost+":"+email)
	if f.ClientErr != nil {
		return f.ClientErr
	}
	f.RemovedEmails = append(f.RemovedEmails, email)
	return nil
}

func (f *Fake) AddStats(host string, stats ...xrayapi.Stat) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Stats == nil {
		f.Stats = map[string][]xrayapi.Stat{}
	}
	f.Stats[host] = append(f.Stats[host], stats...)
}

func (f *Fake) QueryStats(_ context.Context, _ sshutil.Identity, endpoint sshutil.Endpoint, _ int) ([]xrayapi.Stat, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "stats:"+endpoint.SSHHost)
	if f.StatsErr != nil {
		return nil, f.StatsErr
	}
	stats := f.Stats[endpoint.SSHHost]
	delete(f.Stats, endpoint.SSHHost)
	return stats, nil
}
