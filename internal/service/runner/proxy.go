package runner

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	goservice "github.com/SteelDrEgg/go-plugin"
)

type inheritedProxy struct {
	// Unpacked services keep owned listener state outside the source package.
	tempDir    string
	runtimeDir string
	path       string
	listener   inheritedUnixListener
	file       *os.File
	fd         uint32
}

func (p *inheritedProxy) prepare(config *goservice.ClientConfig) error {
	return p.prepareWith(config, func(address *net.UnixAddr) (inheritedUnixListener, error) {
		listener, err := net.ListenUnix("unix", address)
		if err != nil {
			return nil, err
		}
		// The child process owns a duplicate of this listener after launch.
		// Closing the parent's copy must not unlink the socket path while that
		// inherited listener is still serving.
		listener.SetUnlinkOnClose(false)
		return listener, nil
	})
}

type inheritedUnixListener interface {
	File() (*os.File, error)
	Close() error
}

func (p *inheritedProxy) prepareWith(
	config *goservice.ClientConfig,
	listen func(*net.UnixAddr) (inheritedUnixListener, error),
) error {
	if config == nil || config.Cmd == nil || strings.TrimSpace(config.Cmd.Dir) == "" {
		return fmt.Errorf("go-plugin command directory is unavailable")
	}
	if listen == nil {
		return fmt.Errorf("inherited listener factory is unavailable")
	}
	if p.tempDir != "" {
		tempDir, err := filepath.Abs(p.tempDir)
		if err != nil {
			return err
		}
		p.runtimeDir, err = os.MkdirTemp(tempDir, "runtime-")
		if err != nil {
			return err
		}
	} else {
		p.runtimeDir = filepath.Join(filepath.Dir(config.Cmd.Dir), ".runtime")
		if err := os.Mkdir(p.runtimeDir, 0o700); err != nil {
			return err
		}
	}
	if err := os.Chmod(p.runtimeDir, 0o700); err != nil {
		return err
	}
	p.path = filepath.Join(p.runtimeDir, "proxy.sock")
	address := &net.UnixAddr{Name: p.path, Net: "unix"}
	listener, err := listen(address)
	if err != nil {
		return err
	}
	p.listener = listener
	if err := os.Chmod(p.path, 0o600); err != nil {
		p.closeParent()
		return err
	}
	file, err := listener.File()
	if err != nil {
		p.closeParent()
		return err
	}
	p.file = file
	p.fd = uint32(3 + len(config.Cmd.ExtraFiles))
	config.Cmd.ExtraFiles = append(config.Cmd.ExtraFiles, file)
	config.Cmd.Env = append(config.Cmd.Env,
		fmt.Sprintf("ARUPA_PROXY_FD=%d", p.fd),
		"ARUPA_PROXY_LISTENER=proxy",
		"ARUPA_PROXY_NETWORK=unix",
		"ARUPA_PROXY_ADDRESS="+p.path,
	)
	return nil
}

func (p *inheritedProxy) closeParent() {
	if p.file != nil {
		_ = p.file.Close()
		p.file = nil
	}
	if p.listener != nil {
		_ = p.listener.Close()
		p.listener = nil
	}
}

func (p *inheritedProxy) cleanup() {
	p.closeParent()
	if p.runtimeDir != "" {
		_ = os.RemoveAll(p.runtimeDir)
	}
}
