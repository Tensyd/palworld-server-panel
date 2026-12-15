package panel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type upload struct {
	dir    string
	name   string
	form   map[string]string
	parsed modMetadata
}

func (u *upload) close() { _ = os.RemoveAll(u.dir) }

// Stream directly into a private directory on the destination filesystem.
// The parsed payload can then be published by rename, even for multi-GB saves.
func (p *Panel) receiveUpload(w http.ResponseWriter, r *http.Request, kind string) (*upload, error) {
	root, limit, expanded := p.imports, p.saveLimit, p.extractionLimit
	if kind == "mod" {
		root, limit, expanded = path(p.mods, "imports"), p.modLimit, p.modLimit
	}
	if err := safeDir(filepath.Dir(root), root); err != nil {
		return nil, err
	}
	if err := makedir(root); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(root, ".upload-")
	if err != nil {
		return nil, err
	}
	u := &upload{dir: dir, form: make(map[string]string)}
	if err = u.read(w, r, limit); err != nil {
		u.close()
		return nil, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.worker, kind, u.name, strconv.FormatInt(expanded, 10))
	cmd.Dir = dir
	cmd.Env = []string{"LANG=C.UTF-8"}
	result, err := cmd.Output()
	if err != nil {
		u.close()
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 2 {
			return nil, invalid(strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("文件处理程序执行失败：%w", err)
	}
	if err = json.Unmarshal(result, &u.parsed); err != nil || !directory(path(dir, "content")) {
		u.close()
		return nil, errors.New("文件处理程序返回了无效结果")
	}
	return u, nil
}

func (u *upload) read(w http.ResponseWriter, r *http.Request, limit int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit+(1<<20))
	reader, err := r.MultipartReader()
	if err != nil {
		return invalid("请选择上传文件")
	}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return invalid("上传内容无效或超过大小限制")
		}
		key := part.FormName()
		if key != "file" {
			switch key {
			case "name", "slot_id", "notes", "replace_id":
			default:
				continue
			}
			value, err := io.ReadAll(io.LimitReader(part, 65537))
			if err != nil || len(value) > 65536 {
				return invalid("上传表单字段过长")
			}
			u.form[key] = strings.TrimSpace(string(value))
			continue
		}
		if u.name != "" || part.FileName() == "" {
			return invalid("请上传一个文件")
		}
		u.name = filepath.Base(strings.ReplaceAll(part.FileName(), `\`, "/"))
		if !filepath.IsLocal(u.name) || u.name == "." || strings.ContainsRune(u.name, 0) {
			return invalid("文件名无效")
		}
		output, err := os.OpenFile(path(u.dir, "upload"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err != nil {
			return err
		}
		size, err := io.Copy(output, io.LimitReader(part, limit+1))
		closeErr := output.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if size > limit {
			return invalid("上传文件超过大小限制")
		}
	}
	if u.name == "" {
		return invalid("请选择上传文件")
	}
	return nil
}
