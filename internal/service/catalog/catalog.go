// Package catalog discovers and validates service bundles without starting
// their runtime.
package catalog

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"arupa/internal/errs"
	"arupa/internal/service/host"
	"arupa/internal/service/spec"

	goservice "github.com/SteelDrEgg/go-plugin"
	"gopkg.in/yaml.v3"
)

const catalogKVPrefix = "service/catalog/"

type SystemStore interface {
	SystemSet(ns, key string, value []byte)
	SystemDelete(ns, key string)
}

// DiscoveredService is metadata read from info.yaml without executing service
// code.
type DiscoveredService struct {
	Name            string
	Version         string
	Type            spec.ServiceType
	ContractVersion int
	Command         string
	Metadata        map[string]any
	PackagePath     string
}

type Catalog struct {
	kv  SystemStore
	log *slog.Logger
}

func New(kv SystemStore, log *slog.Logger) *Catalog {
	if log == nil {
		log = slog.Default()
	}
	return &Catalog{kv: kv, log: log}
}

func (c *Catalog) Discover(dir string, allowUnpacked bool) ([]DiscoveredService, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			c.log.Warn("service directory does not exist; skipping", "dir", dir)
			return nil, nil
		}
		return nil, errs.Wrap(errs.KindInternal, spec.CodeScanFailed, err, "read service directory")
	}

	var paths []string
	for _, entry := range entries {
		if entry.IsDir() {
			if !allowUnpacked {
				continue
			}
		} else if filepath.Ext(entry.Name()) != ".plg" {
			continue
		}
		paths = append(paths, filepath.Join(dir, entry.Name()))
	}
	sort.Strings(paths)

	seen := make(map[string]struct{}, len(paths))
	out := make([]DiscoveredService, 0, len(paths))
	for _, path := range paths {
		info, err := ReadInfo(path)
		if err != nil {
			c.log.Error("failed to scan service package", "path", path, "err", err)
			continue
		}
		if _, exists := seen[info.Name]; exists {
			c.log.Error("duplicate service name found in packages; keeping first", "name", info.Name, "path", path)
			continue
		}
		seen[info.Name] = struct{}{}
		out = append(out, info)
	}
	return out, nil
}

func (c *Catalog) Publish(info DiscoveredService) {
	data, err := json.Marshal(info)
	if err != nil {
		return
	}
	c.kv.SystemSet(host.SysNamespace, catalogKVPrefix+info.Name, data)
}

func (c *Catalog) Unpublish(name string) {
	c.kv.SystemDelete(host.SysNamespace, catalogKVPrefix+name)
}

func ReadInfo(path string) (DiscoveredService, error) {
	file, err := os.Open(path)
	if err != nil {
		return DiscoveredService{}, invalid(err, "open service package")
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		return DiscoveredService{}, invalid(err, "stat service package")
	}
	var info goservice.Info
	if stat.IsDir() {
		data, err := os.ReadFile(filepath.Join(path, "info.yaml"))
		if err != nil {
			return DiscoveredService{}, invalid(err, "read info.yaml")
		}
		if err := yaml.Unmarshal(data, &info); err != nil {
			return DiscoveredService{}, invalid(err, "parse info.yaml")
		}
	} else {
		info, err = readArchiveInfo(file, stat.Size())
		if err != nil {
			return DiscoveredService{}, err
		}
	}
	return validateInfo(info, path)
}

func readArchiveInfo(file *os.File, size int64) (goservice.Info, error) {
	archive, err := zip.NewReader(file, size)
	if err != nil {
		return goservice.Info{}, invalid(err, "read zip service package")
	}
	for _, entry := range archive.File {
		if filepath.Clean(entry.Name) != "info.yaml" {
			continue
		}
		reader, err := entry.Open()
		if err != nil {
			return goservice.Info{}, invalid(err, "open info.yaml")
		}
		data, err := io.ReadAll(reader)
		_ = reader.Close()
		if err != nil {
			return goservice.Info{}, invalid(err, "read info.yaml")
		}
		var info goservice.Info
		if err := yaml.Unmarshal(data, &info); err != nil {
			return goservice.Info{}, invalid(err, "parse info.yaml")
		}
		return info, nil
	}
	return goservice.Info{}, invalid(nil, "info.yaml not found in service package")
}

func validateInfo(info goservice.Info, path string) (DiscoveredService, error) {
	if strings.TrimSpace(info.Name) == "" {
		return DiscoveredService{}, invalid(nil, "info.yaml Name is required")
	}
	if strings.TrimSpace(info.Version) == "" {
		return DiscoveredService{}, invalid(nil, "info.yaml Version is required")
	}
	serviceType := spec.ServiceType(info.Type)
	switch serviceType {
	case spec.ServiceTypeStatic, spec.ServiceTypeWASM, spec.ServiceTypeGRPC:
	default:
		return DiscoveredService{}, invalid(nil, "info.yaml Type must be static, grpc or wasm")
	}
	if info.ContractVersion != spec.ContractVersion {
		return DiscoveredService{}, invalid(nil, fmt.Sprintf("info.yaml ContractVersion must be %d", spec.ContractVersion))
	}
	if serviceType != spec.ServiceTypeStatic && strings.TrimSpace(info.Command) == "" {
		return DiscoveredService{}, invalid(nil, "info.yaml Command is required")
	}

	return DiscoveredService{
		Name: info.Name, Version: info.Version, Type: serviceType,
		ContractVersion: info.ContractVersion, Command: info.Command,
		Metadata: info.Metadata, PackagePath: path,
	}, nil
}

// invalid reports an unreadable or malformed package. OS and parser errors
// can contain host paths, so they are kept in the cause only.
func invalid(cause error, message string) *errs.Error {
	return errs.Wrap(errs.KindFailed, spec.CodePackageInvalid, cause, message)
}
