package runner

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"

	"arupa/internal/service/instance"
	"arupa/internal/service/spec"

	"gopkg.in/yaml.v3"
)

const manifestVersion = 1

type Manifest struct {
	Version    int              `yaml:"version"`
	Transports []spec.Transport `yaml:"transports"`
	Routes     []spec.Route     `yaml:"routes"`
}

// loadStatic registers a static service's manifest. Its transports and routes
// go through the same owner-scoped binding path as runtime services.
func (l *Loader) loadStatic(ctx context.Context, p *plan, access func() spec.AccessPolicy) (*LoadResult, error) {
	name := p.info.Name
	var undo rollbackStack
	fail := func(err error) (*LoadResult, error) {
		_ = undo.unwind()
		return nil, err
	}

	var root string
	var cleanupDirs []string
	if p.unpacked {
		var err error
		root, err = filepath.Abs(p.info.PackagePath)
		if err != nil {
			return fail(startFailed(err, "resolve static service path"))
		}
	} else {
		var err error
		root, err = extractStaticPackage(ctx, p.tempDir, p.info.PackagePath)
		if err != nil {
			return fail(err)
		}
		cleanupDirs = []string{root}
		undo.push(func() { _ = os.RemoveAll(root) })
	}
	contentRoot := filepath.Join(root, "Content")
	manifest, err := readManifest(filepath.Join(root, "manifest.yaml"))
	if err != nil {
		return fail(err)
	}
	contentInfo, err := os.Stat(contentRoot)
	if err != nil {
		return fail(startFailed(err, "static service Content directory is unavailable"))
	}
	if !contentInfo.IsDir() {
		return fail(startFailed(nil, "static service Content path is not a directory"))
	}

	loaded := instance.New(instance.Options{
		Record: &spec.ServiceRecord{
			InstanceID: name, Name: name, Version: p.info.Version,
			Type: p.info.Type, Path: p.info.PackagePath,
		},
		Access:      access,
		CleanupDirs: cleanupDirs,
	})
	undo.push(loaded.Cancel)
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	if err := l.bindings.Attach(name, loaded, contentRoot, nil); err != nil {
		return fail(err)
	}
	scope := l.bindings.Scope(name)
	scope.Bind(loaded)

	for _, transport := range manifest.Transports {
		if err := scope.RegisterTransport(name, transport); err != nil {
			loaded.MarkDegraded()
		}
	}
	if result := scope.RegisterRoutes(name, manifest.Routes); result.Degraded {
		loaded.MarkDegraded()
	}
	return &LoadResult{Loaded: loaded, RootPath: contentRoot, TempDir: p.tempDir}, nil
}

func readManifest(path string) (Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, startFailed(err, "read manifest.yaml")
	}
	var manifest Manifest
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&manifest); err != nil {
		return Manifest{}, startFailed(err, "parse manifest.yaml")
	}
	if manifest.Version != manifestVersion {
		return Manifest{}, startFailedf(nil, "manifest.yaml version %d is unsupported", manifest.Version)
	}
	return manifest, nil
}

func extractStaticPackage(ctx context.Context, tempDir, packagePath string) (root string, err error) {
	archive, err := zip.OpenReader(packagePath)
	if err != nil {
		return "", startFailed(err, "open static service package")
	}
	defer archive.Close()
	root, err = os.MkdirTemp(tempDir, "plg-")
	if err != nil {
		return "", startFailed(err, "create static service temp directory")
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(root)
			root = ""
		}
	}()
	if err = os.Chmod(root, 0o700); err != nil {
		return "", startFailed(err, "secure static service temp directory")
	}
	for _, entry := range archive.File {
		if err = ctx.Err(); err != nil {
			return "", err
		}
		if err = extractEntry(ctx, root, entry); err != nil {
			return "", err
		}
	}
	return root, nil
}

func extractEntry(ctx context.Context, root string, entry *zip.File) error {
	clean := filepath.Clean(entry.Name)
	if clean == "." || filepath.IsAbs(clean) || clean == ".." ||
		strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return startFailedf(nil, "unsafe archive path %q", entry.Name)
	}
	target := filepath.Join(root, clean)
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return startFailedf(nil, "archive path %q escapes extraction root", entry.Name)
	}
	if entry.FileInfo().Mode()&os.ModeSymlink != 0 {
		return startFailedf(nil, "archive symlink %q is not allowed", entry.Name)
	}
	if entry.FileInfo().IsDir() {
		if err := os.MkdirAll(target, 0o700); err != nil {
			return startFailed(err, "extract static service package")
		}
		return nil
	}
	if !entry.Mode().IsRegular() {
		return startFailedf(nil, "archive entry %q is not a regular file", entry.Name)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return startFailed(err, "extract static service package")
	}
	source, err := entry.Open()
	if err != nil {
		return startFailed(err, "extract static service package")
	}
	defer source.Close()
	destination, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return startFailed(err, "extract static service package")
	}
	_, copyErr := io.Copy(destination, contextReader{ctx: ctx, reader: source})
	closeErr := destination.Close()
	if copyErr != nil {
		return startFailed(copyErr, "extract static service package")
	}
	if closeErr != nil {
		return startFailed(closeErr, "extract static service package")
	}
	return nil
}
