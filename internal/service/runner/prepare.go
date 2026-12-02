package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"strings"

	"arupa/internal/errs"
	"arupa/internal/service/catalog"
	"arupa/internal/service/spec"
)

// plan is the outcome of the prepare phase: everything a launch needs that is
// decided before any resource is acquired.
type plan struct {
	// info is the package metadata re-read at load time.
	info     catalog.DiscoveredService
	unpacked bool
	// tempDir is the extraction directory actually used. Empty means the
	// service has no temporary filesystem state.
	tempDir string
	// contentTempDir is the configured temp directory for Host file Content
	// copies, independent of whether the service itself uses tempDir.
	contentTempDir string
	// params are the environment-resolved registration params.
	params    map[string]string
	runAsUser string
}

// prepare validates the package and configuration without acquiring any
// resource that needs rollback, except the temp directory itself.
func (l *Loader) prepare(
	ctx context.Context,
	scanned catalog.DiscoveredService,
	cfg spec.LaunchConfig,
	tempDir string,
) (*plan, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stat, err := os.Stat(scanned.PackagePath)
	if err != nil {
		return nil, startFailed(err, "stat service package")
	}
	unpacked := stat.IsDir()
	if unpacked && (l.allowUnpacked == nil || !l.allowUnpacked()) {
		return nil, errs.Newf(errs.KindFailed, spec.CodeUnpackedDisabled,
			"unpacked service packages are disabled; enable AllowUnpacked to load %q", scanned.Name)
	}
	current, err := catalog.ReadInfo(scanned.PackagePath)
	if err != nil {
		return nil, err
	}
	if current.Name != scanned.Name {
		return nil, startFailedf(nil, "service package name changed from %q to %q", scanned.Name, current.Name)
	}

	p := &plan{
		info:           current,
		unpacked:       unpacked,
		tempDir:        strings.TrimSpace(tempDir),
		contentTempDir: strings.TrimSpace(tempDir),
	}
	// gRPC still needs a temporary directory for its inherited proxy listener.
	// Unpacked static and WASM services use only their source directories.
	if !unpacked || current.Type == spec.ServiceTypeGRPC {
		if p.tempDir == "" {
			return nil, startFailed(nil, "service temp directory is required")
		}
		if err := os.MkdirAll(p.tempDir, 0o755); err != nil {
			return nil, startFailed(err, "create temp dir")
		}
	} else {
		p.tempDir = ""
	}

	if err := verifyPackageChecksum(ctx, current, cfg); err != nil {
		return nil, err
	}
	if current.Type == spec.ServiceTypeStatic {
		return p, nil
	}
	p.params, err = cfg.ResolveParams(os.LookupEnv)
	if err != nil {
		return nil, startFailedf(err, "resolve params for service %q", current.Name)
	}
	if current.Type == spec.ServiceTypeGRPC {
		p.runAsUser = strings.TrimSpace(cfg.RunAsUser)
	}
	return p, nil
}

// verifyPackageChecksum verifies the raw .plg archive bytes before the archive
// is extracted or its service code is loaded.
func verifyPackageChecksum(ctx context.Context, info catalog.DiscoveredService, cfg spec.LaunchConfig) error {
	expected := cfg.ChecksumSHA256
	if expected == "" {
		return nil
	}

	f, err := os.Open(info.PackagePath)
	if err != nil {
		return startFailedf(err, "verify service %q package checksum: open service package", info.Name)
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return startFailedf(err, "verify service %q package checksum: stat service package", info.Name)
	}
	if stat.IsDir() {
		return startFailedf(nil, "verify service %q package checksum: checksum is not supported for unpacked service packages", info.Name)
	}

	hash := sha256.New()
	if _, err := io.Copy(hash, contextReader{ctx: ctx, reader: f}); err != nil {
		return startFailedf(err, "verify service %q package checksum: hash service package", info.Name)
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if actual != expected {
		return errs.Newf(errs.KindFailed, spec.CodeChecksumMismatch,
			"verify service %q package checksum: checksum mismatch: expected sha256:%s, got sha256:%s",
			info.Name, expected, actual)
	}
	return nil
}

// contextReader makes archive extraction and checksum streaming cancellable
// between bounded file reads, rather than only between startup phases.
type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}
