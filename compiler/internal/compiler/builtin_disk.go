package compiler

// Machine-local disk cache for the parsed toolchain library index. The key
// is derived from the exact compiler/library/mirror hashes recorded in
// PreparedInputs; entries are checksummed, corrupt entries are removed and
// rebuilt from the pinned toolchain files fail-closed.

import (
	"craftland/compiler/internal/blobcodec"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/loader"
	"os"
	"path/filepath"
)

const (
	builtinDiskMagic   = "FCL1BSYM"
	builtinDiskFormat  = uint8(2)
	builtinDiskVersion = "builtin-index-v3"
)

func builtinDiskKey(key builtinCacheKey) string {
	return blobcodec.DiskCacheKey(builtinDiskVersion, key.compilerHash, key.librariesHash, key.mirrorHash)
}

func parseBuiltinIndex(toolchainDir string) (*loader.BuiltinSymbol, error) {
	bs, err := emit.LoadBuiltinSymbol(filepath.Join(toolchainDir, "BuiltinSymbol.json"))
	if err != nil {
		return nil, err
	}
	if err := loader.LoadCallables(toolchainDir, bs); err != nil {
		return nil, err
	}
	return bs, nil
}

func loadBuiltinIndexFromDisk(toolchainDir string, key builtinCacheKey, disk *blobcodec.DiskCache) (*loader.BuiltinSymbol, error) {
	dk := builtinDiskKey(key)
	if disk != nil {
		if data, err := disk.Get(dk); err == nil {
			if payload, err := blobcodec.DecodeDiskEntry(builtinDiskMagic, builtinDiskFormat, data, dk); err == nil {
				if bs, err := loader.DecodeBuiltinSymbol(payload); err == nil &&
					emit.ValidateBuiltinScalars(bs) == nil && emit.ValidateIntrinsics(bs) == nil {
					return bs, nil
				}
			}
			disk.Remove(dk)
		} else if !os.IsNotExist(err) {
			disk.Remove(dk)
		}
	}
	bs, err := parseBuiltinIndex(toolchainDir)
	if err != nil {
		return nil, err
	}
	if disk != nil {
		if payload, err := loader.EncodeBuiltinSymbol(bs); err == nil {
			disk.Put(dk, blobcodec.EncodeDiskEntry(builtinDiskMagic, builtinDiskFormat, dk, payload))
		}
	}
	return bs, nil
}
