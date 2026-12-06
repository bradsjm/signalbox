// Command attach is M0 spike 1. It runs an MCP stdio server image as a
// container, connects the go-sdk client over the Docker attach stream, lists
// tools, calls one tool, and removes the container. DOCKER_HOST selects the
// daemon, so the same program tests a direct socket, a socket proxy, and dind.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// main runs the spike and exits non-zero on the first failure.
func main() {
	// image is the MCP stdio server image under test.
	image := "mcp/time:latest"
	if len(os.Args) > 1 {
		image = os.Args[1]
	}
	// ctx bounds the whole spike run.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if err := run(ctx, image); err != nil {
		log.Fatalf("FAIL: %v", err)
	}
	fmt.Println("PASS")
}

// run executes the attach flow from TDS section 5.4.4 against one image.
func run(ctx context.Context, image string) error {
	// cli is the Docker client configured from DOCKER_HOST and TLS variables.
	cli, err := client.New(client.FromEnv)
	if err != nil {
		return fmt.Errorf("client: %w", err)
	}
	defer cli.Close()

	// ver holds the daemon version facts that the status bar shows.
	ver, err := cli.ServerVersion(ctx, client.ServerVersionOptions{})
	if err != nil {
		return fmt.Errorf("version: %w", err)
	}
	fmt.Printf("daemon: engine %s, api %s, host %s\n", ver.Version, ver.APIVersion, cli.DaemonHost())

	// info checks that /info is reachable (the proxy needs INFO=1).
	info, err := cli.Info(ctx, client.InfoOptions{})
	if err != nil {
		return fmt.Errorf("info: %w", err)
	}
	fmt.Printf("info: %d containers, os %s\n", info.Info.Containers, info.Info.OperatingSystem)

	if err := pull(ctx, cli, image); err != nil {
		return err
	}

	// name is the fixed container name; a stale container with it is removed first.
	name := "sb-spike-attach"
	_, _ = cli.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true})

	// created is the new container with stdin open and no TTY.
	created, err := cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: name,
		Config: &container.Config{
			Image:        image,
			OpenStdin:    true,
			StdinOnce:    false,
			AttachStdin:  true,
			AttachStdout: true,
			AttachStderr: true,
			Tty:          false,
			Labels:       map[string]string{"dev.signalbox.managed": "true", "dev.signalbox.role": "test"},
		},
		HostConfig: &container.HostConfig{
			Init:        boolPtr(true),
			CapDrop:     []string{"ALL"},
			SecurityOpt: []string{"no-new-privileges"},
		},
	})
	if err != nil {
		return fmt.Errorf("create: %w", err)
	}
	defer func() {
		// cleanupCtx lets cleanup run after the main context ends.
		cleanupCtx, done := context.WithTimeout(context.Background(), 30*time.Second)
		defer done()
		_, _ = cli.ContainerRemove(cleanupCtx, created.ID, client.ContainerRemoveOptions{Force: true})
	}()

	// att is the hijacked attach connection. It is opened before start.
	att, err := cli.ContainerAttach(ctx, created.ID, client.ContainerAttachOptions{
		Stream: true, Stdin: true, Stdout: true, Stderr: true,
	})
	if err != nil {
		return fmt.Errorf("attach: %w", err)
	}
	defer att.HijackedResponse.Close()

	if _, err := cli.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		return fmt.Errorf("start: %w", err)
	}

	// stdoutR receives demultiplexed stdout for the MCP client.
	stdoutR, stdoutW := io.Pipe()
	// stderr collects demultiplexed stderr for the failure report.
	stderr := &strings.Builder{}
	go func() {
		_, err := stdcopy.StdCopy(stdoutW, stderr, att.HijackedResponse.Reader)
		stdoutW.CloseWithError(err)
	}()

	// transport runs MCP framing over the attach stream.
	transport := &mcp.IOTransport{Reader: stdoutR, Writer: halfCloser{att.HijackedResponse}}
	// mc is the upstream MCP client, as the gateway would create it.
	mc := mcp.NewClient(&mcp.Implementation{Name: "signalbox-spike", Version: "0.0.0"}, nil)
	// opts selects the first handshake. SPIKE_PROTOCOL=2025-11-25 skips server/discover.
	opts := &mcp.ClientSessionOptions{ProtocolVersion: os.Getenv("SPIKE_PROTOCOL")}
	// connectCtx bounds the handshake, so a server that ignores server/discover fails fast.
	connectCtx, connectCancel := context.WithTimeout(ctx, 20*time.Second)
	defer connectCancel()
	// started marks the time to first successful connect.
	started := time.Now()
	sess, err := mc.Connect(connectCtx, transport, opts)
	if err != nil {
		return fmt.Errorf("mcp connect: %w (stderr: %s)", err, stderr.String())
	}
	fmt.Printf("mcp: connected in %s, protocol %s, server %s %s\n",
		time.Since(started).Round(time.Millisecond), sess.InitializeResult().ProtocolVersion,
		sess.InitializeResult().ServerInfo.Name, sess.InitializeResult().ServerInfo.Version)

	// tools is the upstream tool list.
	tools, err := sess.ListTools(ctx, nil)
	if err != nil {
		return fmt.Errorf("tools/list: %w", err)
	}
	// names collects tool names for the report.
	names := []string{}
	for _, t := range tools.Tools {
		names = append(names, t.Name)
	}
	fmt.Printf("tools: %v\n", names)

	// res is the result of one real tool call.
	res, err := sess.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_current_time",
		Arguments: map[string]any{"timezone": "UTC"},
	})
	if err != nil {
		return fmt.Errorf("tools/call: %w", err)
	}
	if res.IsError || len(res.Content) == 0 {
		return errors.New("tools/call returned an error result")
	}
	if tc, ok := res.Content[0].(*mcp.TextContent); ok {
		fmt.Printf("call: %s\n", firstLine(tc.Text))
	}

	// A 1 MiB argument checks large frames through the attach stream and proxy.
	big := strings.Repeat("x", 1<<20)
	if _, err := sess.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_current_time",
		Arguments: map[string]any{"timezone": "UTC", "pad": big},
	}); err != nil {
		fmt.Printf("large frame: call error (accepted, the server may reject unknown args): %v\n", err)
	} else {
		fmt.Println("large frame: 1 MiB request passed")
	}

	// Closing the session ends stdin; the container should exit by itself.
	if err := sess.Close(); err != nil {
		fmt.Printf("close: %v\n", err)
	}
	// waitRes reports container exit after stdin closes.
	waitRes := cli.ContainerWait(ctx, created.ID, client.ContainerWaitOptions{Condition: container.WaitConditionNotRunning})
	select {
	case st := <-waitRes.Result:
		fmt.Printf("exit after stdin close: status %d\n", st.StatusCode)
	case err := <-waitRes.Error:
		return fmt.Errorf("wait: %w", err)
	case <-time.After(15 * time.Second):
		fmt.Println("exit after stdin close: still running after 15 s (gateway must stop it)")
	}
	return nil
}

// pull fetches the image when it is missing and drains the progress stream.
func pull(ctx context.Context, cli *client.Client, image string) error {
	if _, err := cli.ImageInspect(ctx, image); err == nil {
		return nil
	}
	// rc is the NDJSON pull progress stream.
	rc, err := cli.ImagePull(ctx, image, client.ImagePullOptions{})
	if err != nil {
		return fmt.Errorf("pull: %w", err)
	}
	defer rc.Close()
	_, err = io.Copy(io.Discard, rc)
	return err
}

// halfCloser adapts the hijacked connection so Close ends stdin only.
type halfCloser struct {
	// hr is the hijacked attach response.
	hr client.HijackedResponse
}

// Write sends bytes to the container stdin.
func (h halfCloser) Write(p []byte) (int, error) { return h.hr.Conn.Write(p) }

// Close half-closes the connection, which signals EOF on container stdin.
func (h halfCloser) Close() error { return h.hr.CloseWrite() }

// boolPtr returns a pointer to b.
func boolPtr(b bool) *bool { return &b }

// firstLine returns the first line of s, capped at 120 characters.
func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	if len(s) > 120 {
		s = s[:120]
	}
	return s
}
