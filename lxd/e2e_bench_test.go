package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/canonical/lxd/client"
	"github.com/canonical/lxd/lxd/sys"
	"github.com/canonical/lxd/shared/api"
)

// newBenchDaemon creates a test daemon for benchmarking. It returns the daemon,
// a connected client, and a cleanup function. The daemon is fully initialized
// including dqlite, event server, and REST API.
func newBenchDaemon(b *testing.B) (*Daemon, lxd.InstanceServer, func()) {
	b.Helper()

	os, osCleanup := sys.NewTestOS(b)

	daemon := newDaemon(newConfig(), os)
	require.NoError(b, daemon.Init())

	client, err := lxd.ConnectLXDUnix(daemon.os.GetUnixSocket(), nil)
	require.NoError(b, err)

	cleanup := func() {
		_ = daemon.Stop(context.Background(), unix.SIGQUIT)
		osCleanup()
	}

	return daemon, client, cleanup
}

// BenchmarkE2E_GetServer measures the full round-trip for GET /1.0.
// This exercises: unix socket -> HTTP handler -> auth (ucred) -> route dispatch ->
// api10Get handler -> config reads -> DB access -> JSON serialization -> response.
func BenchmarkE2E_GetServer(b *testing.B) {
	_, client, cleanup := newBenchDaemon(b)
	defer cleanup()

	// Warm up: verify the endpoint works.
	server, _, err := client.GetServer()
	require.NoError(b, err)
	require.Equal(b, api.AuthTrusted, server.Auth)

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_, _, err := client.GetServer()
		if err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkE2E_GetServerRaw uses raw HTTP to measure the full stack
// without client-side overhead, isolating the server path more precisely.
func BenchmarkE2E_GetServerRaw(b *testing.B) {
	daemon, _, cleanup := newBenchDaemon(b)
	defer cleanup()

	socketPath := daemon.os.GetUnixSocket()
	httpClient := unixHTTPClient(socketPath)

	// Warm up.
	resp, err := httpClient.Get("http://unix/1.0")
	require.NoError(b, err)
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		resp, err := httpClient.Get("http://unix/1.0")
		if err != nil {
			b.Fatal(err)
		}

		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
}

// BenchmarkE2E_ListInstances measures GET /1.0/instances (empty list).
// This exercises the full instances listing path through:
// auth -> permission checker -> DB transaction -> project resolution -> instance enumeration -> JSON response.
func BenchmarkE2E_ListInstances(b *testing.B) {
	_, client, cleanup := newBenchDaemon(b)
	defer cleanup()

	// Warm up.
	instances, err := client.GetInstances(lxd.GetInstancesArgs{})
	require.NoError(b, err)
	require.Empty(b, instances)

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_, err := client.GetInstances(lxd.GetInstancesArgs{})
		if err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkE2E_ListProfiles measures GET /1.0/profiles.
// This exercises: auth -> DB transaction -> profile enumeration -> API struct conversion -> JSON serialization.
func BenchmarkE2E_ListProfiles(b *testing.B) {
	_, client, cleanup := newBenchDaemon(b)
	defer cleanup()

	// Warm up.
	profiles, err := client.GetProfiles()
	require.NoError(b, err)
	require.NotEmpty(b, profiles) // default profile should exist

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_, err := client.GetProfiles()
		if err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkE2E_GetProfile measures GET /1.0/profiles/default.
// Single-entity retrieval path.
func BenchmarkE2E_GetProfile(b *testing.B) {
	_, client, cleanup := newBenchDaemon(b)
	defer cleanup()

	// Warm up.
	profile, _, err := client.GetProfile("default")
	require.NoError(b, err)
	require.Equal(b, "default", profile.Name)

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_, _, err := client.GetProfile("default")
		if err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkE2E_ListOperations measures GET /1.0/operations.
// This exercises the operations listing path through auth, DB, and response serialization.
func BenchmarkE2E_ListOperations(b *testing.B) {
	_, client, cleanup := newBenchDaemon(b)
	defer cleanup()

	// Warm up.
	ops, err := client.GetOperations()
	require.NoError(b, err)
	_ = ops

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_, err := client.GetOperations()
		if err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkE2E_ListStoragePools measures GET /1.0/storage-pools.
// Exercises: auth -> DB query -> pool enumeration -> JSON serialization.
func BenchmarkE2E_ListStoragePools(b *testing.B) {
	_, client, cleanup := newBenchDaemon(b)
	defer cleanup()

	// Warm up.
	pools, err := client.GetStoragePools()
	require.NoError(b, err)
	_ = pools

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_, err := client.GetStoragePools()
		if err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkE2E_ListProjects measures GET /1.0/projects.
// Exercises: auth -> permission checker -> DB transaction -> JSON serialization.
func BenchmarkE2E_ListProjects(b *testing.B) {
	_, client, cleanup := newBenchDaemon(b)
	defer cleanup()

	// Warm up.
	projects, err := client.GetProjects()
	require.NoError(b, err)
	require.NotEmpty(b, projects) // default project

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_, err := client.GetProjects()
		if err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkE2E_GetServerParallel measures concurrent GET /1.0 requests.
// This reveals lock contention, connection handling overhead, and
// serialization bottlenecks under concurrent load.
func BenchmarkE2E_GetServerParallel(b *testing.B) {
	daemon, _, cleanup := newBenchDaemon(b)
	defer cleanup()

	socketPath := daemon.os.GetUnixSocket()

	b.ResetTimer()
	b.ReportAllocs()

	b.RunParallel(func(pb *testing.PB) {
		// Each goroutine gets its own client (own connection).
		client, err := lxd.ConnectLXDUnix(socketPath, nil)
		if err != nil {
			b.Fatal(err)
		}

		for pb.Next() {
			_, _, err := client.GetServer()
			if err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkE2E_ListInstancesParallel measures concurrent instance listing.
func BenchmarkE2E_ListInstancesParallel(b *testing.B) {
	daemon, _, cleanup := newBenchDaemon(b)
	defer cleanup()

	socketPath := daemon.os.GetUnixSocket()

	b.ResetTimer()
	b.ReportAllocs()

	b.RunParallel(func(pb *testing.PB) {
		client, err := lxd.ConnectLXDUnix(socketPath, nil)
		if err != nil {
			b.Fatal(err)
		}

		for pb.Next() {
			_, err := client.GetInstances(lxd.GetInstancesArgs{})
			if err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkE2E_MixedReadWorkload simulates a realistic mixed workload
// of different API reads hitting the server concurrently.
func BenchmarkE2E_MixedReadWorkload(b *testing.B) {
	daemon, _, cleanup := newBenchDaemon(b)
	defer cleanup()

	socketPath := daemon.os.GetUnixSocket()

	b.ResetTimer()
	b.ReportAllocs()

	b.RunParallel(func(pb *testing.PB) {
		client, err := lxd.ConnectLXDUnix(socketPath, nil)
		if err != nil {
			b.Fatal(err)
		}

		i := 0
		for pb.Next() {
			switch i % 4 {
			case 0:
				_, _, err = client.GetServer()
			case 1:
				_, err = client.GetInstances(lxd.GetInstancesArgs{})
			case 2:
				_, err = client.GetProfiles()
			case 3:
				_, err = client.GetProjects()
			}
			if err != nil {
				b.Fatal(err)
			}
			i++
		}
	})
}

// BenchmarkE2E_CreateUpdateDeleteProfile benchmarks the full write path:
// create a profile, update it, delete it.
// This exercises write path through: auth -> validation -> DB write -> event dispatch -> response.
func BenchmarkE2E_CreateUpdateDeleteProfile(b *testing.B) {
	_, client, cleanup := newBenchDaemon(b)
	defer cleanup()

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		name := fmt.Sprintf("bench-profile-%d", i)

		// Create
		err := client.CreateProfile(api.ProfilesPost{
			Name: name,
			ProfilePut: api.ProfilePut{
				Description: "benchmark profile",
				Config:      map[string]string{"user.test": "value"},
			},
		})
		if err != nil {
			b.Fatal(err)
		}

		// Update
		_, err = client.UpdateProfile(name, api.ProfilePut{
			Description: "updated benchmark profile",
			Config:      map[string]string{"user.test": "updated"},
		}, "")
		if err != nil {
			b.Fatal(err)
		}

		// Delete
		err = client.DeleteProfile(name)
		if err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkE2E_CreateDeleteProject benchmarks project lifecycle.
func BenchmarkE2E_CreateDeleteProject(b *testing.B) {
	_, client, cleanup := newBenchDaemon(b)
	defer cleanup()

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		name := fmt.Sprintf("bench-project-%d", i)

		err := client.CreateProject(api.ProjectsPost{
			Name: name,
			ProjectPut: api.ProjectPut{
				Description: "benchmark project",
				Config: map[string]string{
					"features.images":   "false",
					"features.profiles": "false",
				},
			},
		})
		if err != nil {
			b.Fatal(err)
		}

		_, err = client.DeleteProject(name, false)
		if err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkE2E_JSONSerialization measures the JSON serialization overhead
// for typical API responses by capturing and decoding raw responses.
func BenchmarkE2E_JSONSerialization(b *testing.B) {
	_, client, cleanup := newBenchDaemon(b)
	defer cleanup()

	// Get a baseline server response to measure its serialization cost.
	server, _, err := client.GetServer()
	require.NoError(b, err)

	// Construct the full API response that the server would serialize.
	resp := api.ResponseRaw{
		Type:       api.SyncResponse,
		Status:     "Success",
		StatusCode: 200,
		Metadata:   server,
	}

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		data, err := json.Marshal(resp)
		if err != nil {
			b.Fatal(err)
		}

		// Also measure the decode path (client side).
		var decoded api.ResponseRaw
		if err := json.Unmarshal(data, &decoded); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkE2E_RawHTTPGetServer measures the raw HTTP round-trip using
// direct HTTP calls to the unix socket, bypassing the LXD client library
// to isolate pure server-side performance.
func BenchmarkE2E_RawHTTPGetServer(b *testing.B) {
	daemon, _, cleanup := newBenchDaemon(b)
	defer cleanup()

	socketPath := daemon.os.GetUnixSocket()

	httpClient := unixHTTPClient(socketPath)

	// Warm up.
	resp, err := httpClient.Get("http://unix/1.0")
	require.NoError(b, err)
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	require.Equal(b, 200, resp.StatusCode)

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		resp, err := httpClient.Get("http://unix/1.0")
		if err != nil {
			b.Fatal(err)
		}

		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
}

// BenchmarkE2E_RawHTTPListInstances measures raw HTTP GET /1.0/instances.
func BenchmarkE2E_RawHTTPListInstances(b *testing.B) {
	daemon, _, cleanup := newBenchDaemon(b)
	defer cleanup()

	socketPath := daemon.os.GetUnixSocket()
	httpClient := unixHTTPClient(socketPath)

	// Warm up.
	resp, err := httpClient.Get("http://unix/1.0/instances")
	require.NoError(b, err)
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	require.Equal(b, 200, resp.StatusCode)

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		resp, err := httpClient.Get("http://unix/1.0/instances")
		if err != nil {
			b.Fatal(err)
		}

		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
}

// BenchmarkE2E_RawHTTPParallel measures parallel raw HTTP throughput.
func BenchmarkE2E_RawHTTPParallel(b *testing.B) {
	daemon, _, cleanup := newBenchDaemon(b)
	defer cleanup()

	socketPath := daemon.os.GetUnixSocket()

	b.ResetTimer()
	b.ReportAllocs()

	b.RunParallel(func(pb *testing.PB) {
		httpClient := unixHTTPClient(socketPath)

		for pb.Next() {
			resp, err := httpClient.Get("http://unix/1.0")
			if err != nil {
				b.Fatal(err)
			}

			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	})
}

// BenchmarkE2E_ProfileCRUDParallel measures concurrent profile CRUD operations.
func BenchmarkE2E_ProfileCRUDParallel(b *testing.B) {
	daemon, _, cleanup := newBenchDaemon(b)
	defer cleanup()

	socketPath := daemon.os.GetUnixSocket()

	b.ResetTimer()
	b.ReportAllocs()

	b.RunParallel(func(pb *testing.PB) {
		client, err := lxd.ConnectLXDUnix(socketPath, nil)
		if err != nil {
			b.Fatal(err)
		}

		// Use goroutine-unique IDs to avoid name collisions across parallel goroutines.
		gID := fmt.Sprintf("%p", pb)
		i := 0
		for pb.Next() {
			name := fmt.Sprintf("bench-par-%s-%d", gID, i)

			err := client.CreateProfile(api.ProfilesPost{
				Name: name,
				ProfilePut: api.ProfilePut{
					Description: "parallel benchmark",
					Config:      map[string]string{"user.test": "value"},
				},
			})
			if err != nil {
				b.Fatal(err)
			}

			err = client.DeleteProfile(name)
			if err != nil {
				b.Fatal(err)
			}

			i++
		}
	})
}

// BenchmarkE2E_APIMetadataConfig measures GET /1.0/metadata/configuration.
// This is a heavy endpoint that generates metadata for all config keys.
func BenchmarkE2E_APIMetadataConfig(b *testing.B) {
	daemon, _, cleanup := newBenchDaemon(b)
	defer cleanup()

	socketPath := daemon.os.GetUnixSocket()
	httpClient := unixHTTPClient(socketPath)

	// Warm up.
	resp, err := httpClient.Get("http://unix/1.0/metadata/configuration")
	require.NoError(b, err)
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		resp, err := httpClient.Get("http://unix/1.0/metadata/configuration")
		if err != nil {
			b.Fatal(err)
		}

		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
}

// BenchmarkE2E_ListCertificates measures GET /1.0/certificates.
func BenchmarkE2E_ListCertificates(b *testing.B) {
	_, client, cleanup := newBenchDaemon(b)
	defer cleanup()

	// Warm up.
	_, err := client.GetCertificates()
	require.NoError(b, err)

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_, err := client.GetCertificates()
		if err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkE2E_ListNetworks measures GET /1.0/networks.
func BenchmarkE2E_ListNetworks(b *testing.B) {
	_, client, cleanup := newBenchDaemon(b)
	defer cleanup()

	// Warm up.
	_, err := client.GetNetworks()
	require.NoError(b, err)

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		_, err := client.GetNetworks()
		if err != nil {
			b.Fatal(err)
		}
	}
}

// unixHTTPClient returns an HTTP client configured to connect to a unix socket.
func unixHTTPClient(socketPath string) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return net.Dial("unix", socketPath)
			},
		},
	}
}

// BenchmarkE2E_SequentialMultiEndpoint simulates a client making
// sequential calls to multiple endpoints in a typical usage pattern.
func BenchmarkE2E_SequentialMultiEndpoint(b *testing.B) {
	_, client, cleanup := newBenchDaemon(b)
	defer cleanup()

	// Warm up all paths.
	_, _, _ = client.GetServer()
	_, _ = client.GetInstances(lxd.GetInstancesArgs{})
	_, _ = client.GetProfiles()
	_, _ = client.GetProjects()
	_, _ = client.GetStoragePools()

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		// Simulate a client session: connect, check server, list resources.
		if _, _, err := client.GetServer(); err != nil {
			b.Fatal(err)
		}

		if _, err := client.GetInstances(lxd.GetInstancesArgs{}); err != nil {
			b.Fatal(err)
		}

		if _, err := client.GetProfiles(); err != nil {
			b.Fatal(err)
		}

		if _, err := client.GetProjects(); err != nil {
			b.Fatal(err)
		}

		if _, err := client.GetStoragePools(); err != nil {
			b.Fatal(err)
		}
	}
}

// Ensure unused imports don't cause issues.
var _ = strings.Contains
