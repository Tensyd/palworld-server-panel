package panel

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func text(value any) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

func exists(name string) bool { _, err := os.Lstat(name); return err == nil }
func regular(name string) bool {
	info, err := os.Lstat(name)
	return err == nil && info.Mode().IsRegular()
}
func directory(name string) bool { info, err := os.Lstat(name); return err == nil && info.IsDir() }
func makedir(dir string) error   { return os.MkdirAll(dir, 0755) }

func readJSON(name string, dst any) error {
	data, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(name), err)
	}
	return nil
}

// Optional display state can be missing on first boot. Catalogs, backups
// and recovery markers use readJSON, where a read error must abort the write.
func optional(name string) object {
	var value object
	if readJSON(name, &value) != nil || value == nil {
		return object{}
	}
	return value
}

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func writeFile(name string, data []byte) error {
	dir := filepath.Dir(name)
	if err := makedir(dir); err != nil {
		return err
	}
	mode := fs.FileMode(0644)
	if old, err := os.Lstat(name); err == nil {
		if !old.Mode().IsRegular() {
			return fmt.Errorf("拒绝写入非常规文件 %s", name)
		}
		mode = old.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}
	return atomicWrite(name, data, mode)
}

func atomicWrite(name string, contents []byte, mode fs.FileMode) error {
	file, err := os.CreateTemp(filepath.Dir(name), ".panel-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(contents); err == nil {
		err = file.Chmod(mode)
	}
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Rename(file.Name(), name); err != nil {
		return err
	}
	return syncDir(filepath.Dir(name))
}

func saveJSON(name string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(name, append(data, '\n'))
}

func appendLine(name, line string) error {
	if err := makedir(filepath.Dir(name)); err != nil {
		return err
	}
	f, err := os.OpenFile(name, os.O_APPEND|os.O_CREATE|os.O_WRONLY|syscall.O_NOFOLLOW, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(line + "\n")
	return err
}

func tail(name string, lines int) []string {
	out := []string{}
	f, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return out
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() == 0 || lines <= 0 {
		return out
	}
	// Polls usually need a few KB. Expand only for longer records, up to
	// the same 256 KiB window even when the audit file is several GB.
	capBytes := min(int64(256<<10), stat.Size())
	size := min(capBytes, max(int64(4096), int64(lines)*192))
	var buf []byte
	for {
		buf = make([]byte, size)
		if _, err = f.ReadAt(buf, stat.Size()-size); err != nil {
			return out
		}
		if size == capBytes || bytes.Count(buf, []byte("\n")) > lines {
			break
		}
		size = min(size*2, capBytes)
	}
	if stat.Size() > size {
		_, buf, _ = bytes.Cut(buf, []byte("\n"))
	}
	if len(buf) == 0 {
		return out
	}
	data := strings.Split(strings.TrimSuffix(string(buf), "\n"), "\n")
	return data[max(0, len(data)-lines):]
}

func (p *Panel) audit(ip, action string, success bool, details object) {
	event := object{"ts": now(), "source_ip": ip, "action": action, "success": success}
	for key, value := range details {
		event[key] = value
	}
	if b, err := json.Marshal(event); err == nil {
		_ = appendLine(p.auditFile, string(b))
	}
}

var errBusy = errors.New("已有存档、更新或服务操作正在进行，请等待完成后再试")

func lockFile(name string, nonblocking bool) (*os.File, error) {
	if err := makedir(filepath.Dir(name)); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0644)
	if err != nil {
		return nil, err
	}
	flags := syscall.LOCK_EX
	if nonblocking {
		flags |= syscall.LOCK_NB
	}
	if err = syscall.Flock(int(f.Fd()), flags); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errBusy
		}
		return nil, err
	}
	return f, nil
}

// Hold the descriptor across the entire mutation, including background
// work. f.Close releases the flock even if the worker exits unexpectedly.
func (p *Panel) acquire(owner string) (*os.File, error) {
	f, err := lockFile(path(p.saves, ".operation.lock"), true)
	if err != nil {
		return nil, err
	}
	if owner != "mods-recovery" && (exists(p.modTxn) || optional(p.job)["running"] == true) {
		f.Close()
		return nil, fmt.Errorf("%w，MOD 部署需要恢复", errBusy)
	}
	if owner != "saves-recovery" && exists(p.saveTxn) {
		f.Close()
		return nil, fmt.Errorf("%w，存档切换需要恢复", errBusy)
	}
	if owner != "docker-update" && p.docker != nil && optional(p.updateFile)["running"] == true {
		f.Close()
		return nil, fmt.Errorf("%w，容器更新还在进行", errBusy)
	}
	if err = f.Truncate(0); err == nil {
		_, err = fmt.Fprintf(f, "%s %d %s\n", owner, os.Getpid(), now())
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func within(name, root string) bool {
	rel, err := filepath.Rel(root, name)
	return err == nil && filepath.IsLocal(rel)
}

func safeDir(root, dir string) error {
	if !within(dir, root) {
		return invalid("路径超出管理目录")
	}
	for current := dir; ; current = filepath.Dir(current) {
		stat, err := os.Lstat(current)
		if err == nil && !stat.IsDir() {
			return invalid("目录包含符号链接或非常规文件")
		}
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if current == root {
			return nil
		}
		if filepath.Dir(current) == current {
			return invalid("无效路径")
		}
	}
}

func copyFile(source, dest string) error {
	in, err := os.OpenFile(source, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer in.Close()
	stat, err := in.Stat()
	if err != nil {
		return err
	}
	if !stat.Mode().IsRegular() {
		return invalid("拒绝复制符号链接或特殊文件")
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_EXCL, stat.Mode().Perm())
	if err != nil {
		return err
	}
	size, err := io.Copy(out, in)
	if err == nil && size != stat.Size() {
		err = errors.New("复制期间文件大小改变")
	}
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Chtimes(dest, stat.ModTime(), stat.ModTime())
}

type treeSummary struct {
	size   int64
	latest time.Time
}

func (s treeSummary) updated() string {
	if s.latest.IsZero() {
		return ""
	}
	return s.latest.UTC().Format(time.RFC3339)
}

// An empty destination requests a read-only walk. Size and newest timestamp
// come from the same traversal even for large worlds.
func scanTree(source, dest string) (treeSummary, error) {
	var result treeSummary
	if dest != "" && within(dest, source) {
		return result, invalid("不能将目录复制到自身内部")
	}
	err := filepath.WalkDir(source, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, name)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if dest != "" {
				return makedir(path(dest, rel))
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			if dest == "" {
				return nil
			}
			return invalid("不能复制符号链接或特殊文件")
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		result.size += info.Size()
		if info.ModTime().After(result.latest) {
			result.latest = info.ModTime()
		}
		if dest != "" {
			return copyFile(name, path(dest, rel))
		}
		return nil
	})
	return result, err
}
