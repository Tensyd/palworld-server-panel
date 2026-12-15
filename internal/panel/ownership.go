package panel

import (
	"errors"
	"fmt"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// Older installers wrote the operation lock and logs as root. Repair those
// inodes in place. Replacing a lock file would allow two concurrent workers.
// Walk with directory descriptors so the panel account cannot redirect a
// privileged chown through a symlink. Never chmod existing user directories.
func installPath(name string, directory bool, uid, gid int) error {
	if !filepath.IsAbs(name) || name == "/" || filepath.Clean(name) != name {
		return fmt.Errorf("部署路径无效：%q", name)
	}
	const flags = syscall.O_NOFOLLOW | syscall.O_CLOEXEC | syscall.O_RDONLY | syscall.O_NONBLOCK
	fd, err := syscall.Open("/", flags|syscall.O_DIRECTORY, 0)
	if err != nil {
		return err
	}
	defer func() { syscall.Close(fd) }()
	parts := strings.Split(name[1:], "/")
	for i, part := range parts {
		options := flags
		if directory || i < len(parts)-1 {
			options |= syscall.O_DIRECTORY
		}
		next, err := syscall.Openat(fd, part, options, 0)
		if errors.Is(err, syscall.ENOENT) {
			if !directory {
				return nil
			}
			if err = syscall.Mkdirat(fd, part, 0755); err != nil && !errors.Is(err, syscall.EEXIST) {
				return err
			}
			next, err = syscall.Openat(fd, part, options, 0)
		}
		if err != nil {
			return fmt.Errorf("打开 %s：%w", name, err)
		}
		syscall.Close(fd)
		fd = next
	}
	var stat syscall.Stat_t
	if err = syscall.Fstat(fd, &stat); err != nil {
		return err
	}
	if !directory && (stat.Mode&syscall.S_IFMT != syscall.S_IFREG || stat.Nlink != 1) {
		return fmt.Errorf("不能修改特殊文件或硬链接的所有权：%s", name)
	}
	if stat.Uid == 0 {
		return syscall.Fchown(fd, uid, gid)
	}
	return nil
}

func (p *Panel) prepareData() error {
	account, err := user.Lookup(p.user)
	if err != nil {
		return err
	}
	uid, err := strconv.Atoi(account.Uid)
	if err != nil || uid <= 0 {
		return errors.New("运行账户必须是普通用户")
	}
	gid, err := strconv.Atoi(account.Gid)
	if err != nil {
		return err
	}
	for _, dir := range []string{p.data, p.game, filepath.Dir(p.steamcmd), p.saves} {
		if err = installPath(dir, true, uid, gid); err != nil {
			return err
		}
	}
	for _, name := range []string{path(p.saves, ".operation.lock"), p.auditFile, p.installLog, p.updateLog} {
		if err = installPath(name, false, uid, gid); err != nil {
			return err
		}
	}
	return nil
}
