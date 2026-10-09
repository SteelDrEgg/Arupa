//go:build unix

package files

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"syscall"
)

type identity struct {
	key      string
	local    bool
	uid, gid uint32
	groups   []uint32
}

func resolveIdentity(name string) (identity, error) {
	if name == "" {
		return identity{key: "current", local: true}, nil
	}
	account, err := user.Lookup(name)
	if err != nil {
		return identity{}, failure(InvalidArgument, "unknown RunAsUser")
	}
	uid, err := strconv.ParseUint(account.Uid, 10, 32)
	if err != nil {
		return identity{}, err
	}
	gid, err := strconv.ParseUint(account.Gid, 10, 32)
	if err != nil {
		return identity{}, err
	}
	id := identity{key: fmt.Sprintf("%d:%d", uid, gid), uid: uint32(uid), gid: uint32(gid), local: int(uid) == os.Geteuid() && int(gid) == os.Getegid()}
	if id.local {
		return id, nil
	}
	groups, err := account.GroupIds()
	if err != nil {
		return identity{}, err
	}
	for _, group := range groups {
		value, err := strconv.ParseUint(group, 10, 32)
		if err != nil {
			return identity{}, err
		}
		id.groups = append(id.groups, uint32(value))
	}
	return id, nil
}
func configureHelper(cmd *exec.Cmd, id identity, content *os.File) error {
	if content != nil {
		cmd.ExtraFiles = []*os.File{content}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: id.uid, Gid: id.gid, Groups: id.groups}}
	return nil
}
func ownContent(path string, id identity) error {
	if id.local {
		return nil
	}
	return os.Chown(path, int(id.uid), int(id.gid))
}
func nonblockFlag() int { return syscall.O_NONBLOCK }
