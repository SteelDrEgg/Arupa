//go:build !unix

package files

import (
	"os"
	"os/exec"
)

type identity struct {
	key   string
	local bool
}

func resolveIdentity(name string) (identity, error) {
	if name != "" {
		return identity{}, failure(Unsupported, "RunAsUser file access is not supported on this platform")
	}
	return identity{key: "current", local: true}, nil
}
func configureHelper(*exec.Cmd, identity, *os.File) error {
	return failure(Unsupported, "file identity helpers are not supported on this platform")
}
func ownContent(string, identity) error { return nil }
func nonblockFlag() int                 { return 0 }
