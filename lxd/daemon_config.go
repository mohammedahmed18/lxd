package main

import (
	"maps"

	clusterConfig "github.com/canonical/lxd/lxd/cluster/config"
	"github.com/canonical/lxd/lxd/state"
	"github.com/canonical/lxd/shared"
)

func daemonConfigRender(state *state.State) (map[string]string, error) {
	config := map[string]string{}

	// Turn the config into a JSON-compatible map.
	maps.Copy(config, state.GlobalConfig.Dump())

	// Use the already-cached local config instead of hitting the DB.
	// state.LocalConfig is kept in sync by the daemon when config changes.
	maps.Copy(config, state.LocalConfig.Dump())

	return config, nil
}

func daemonConfigSetProxy(d *Daemon, config *clusterConfig.Config) {
	// Update the cached proxy function
	d.proxy = shared.ProxyFromConfig(
		config.ProxyHTTPS(),
		config.ProxyHTTP(),
		config.ProxyIgnoreHosts(),
	)

	if d.oidcVerifier != nil {
		d.oidcVerifier.ExpireConfig()
	}
}
