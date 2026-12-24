package main

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"regexp"
	"runtime"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

const (
	ImageShadowsocks     = "IMAGE_SHADOWSOCKS"
	ImageShadowsocksRust = "IMAGE_SHADOWSOCKS_RUST"
	ImageVmess           = "IMAGE_VMESS"
	ImageVmessLatest     = "IMAGE_VMESS_LATEST"
	ImageVless           = "IMAGE_VLESS"
	ImageTrojan          = "IMAGE_TROJAN"
	ImageTrojanGo        = "IMAGE_TROJAN_GO"
	ImageSnell           = "IMAGE_SNELL"
	ImageXray            = "IMAGE_XRAY"
	ImageHysteria        = "IMAGE_HYSTERIA"
)

var (
	tcp                 = network.MustParsePort("10002/tcp")
	udp                 = network.MustParsePort("10002/udp")
	defaultExposedPorts = network.PortSet{tcp: {}, udp: {}}
	defaultPortBindings = network.PortMap{
		tcp: {{HostIP: netip.IPv4Unspecified(), HostPort: "10002"}},
		udp: {{HostIP: netip.IPv4Unspecified(), HostPort: "10002"}},
	}
	imageID = regexp.MustCompile("^sha256:[a-f0-9]{64}$")
)

// The upstream tests supply a fixture name. Only use a local immutable image
// selected by the operator, never pull an arbitrary tag during initialization.
func startContainer(cfg *container.Config, hostCfg *container.HostConfig, name string) (string, error) {
	key := "MIHOMO_" + cfg.Image
	id := os.Getenv(key)
	if !imageID.MatchString(id) {
		return "", fmt.Errorf("set %s to the local sha256 image ID for this test", key)
	}
	config := *cfg
	config.Image = id
	if runtime.GOOS != "darwin" && hostCfg.NetworkMode == "" {
		hostCfg.NetworkMode = "host"
	}
	c, err := client.New(client.FromEnv)
	if err != nil {
		return "", err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	result, err := c.ContainerCreate(ctx, client.ContainerCreateOptions{Config: &config, HostConfig: hostCfg, Name: name})
	if err != nil {
		return "", err
	}
	if result.ID == "" {
		return "", errors.New("Docker did not return a container ID")
	}
	if _, err := c.ContainerStart(ctx, result.ID, client.ContainerStartOptions{}); err != nil {
		return "", errors.Join(err, removeContainer(c, result.ID))
	}
	logs, err := c.ContainerLogs(ctx, result.ID, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true})
	if err != nil {
		return "", errors.Join(err, removeContainer(c, result.ID))
	}
	defer logs.Close()
	_, err = stdcopy.StdCopy(os.Stderr, os.Stderr, logs)
	if err != nil {
		return "", errors.Join(err, removeContainer(c, result.ID))
	}
	return result.ID, nil
}

func removeContainer(c *client.Client, id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := c.ContainerRemove(ctx, id, client.ContainerRemoveOptions{Force: true})
	return err
}

func cleanContainer(id string) error {
	c, err := client.New(client.FromEnv)
	if err != nil {
		return err
	}
	defer c.Close()
	return removeContainer(c, id)
}
