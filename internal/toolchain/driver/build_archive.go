package driver

import (
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"

	"kigumi/internal/toolchain/artifact"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/native/link"
	"kigumi/internal/toolchain/native/object"
)

// splitArchiveCFlags keeps linker-shaped flags out of buildArchive's compile-only step; zig cc corrupts objects when --gc-sections reaches a -c invocation.
func splitArchiveCFlags(flags []string) (compile, linkerLike []string, err error) {
	for i := 0; i < len(flags); i++ {
		f := flags[i]
		if strings.HasPrefix(f, "-Wl,") || strings.HasPrefix(f, "-l") || strings.HasPrefix(f, "-L") || strings.HasPrefix(f, "-T") {
			linkerLike = append(linkerLike, f)
			if f == "-l" || f == "-L" || f == "-T" {
				if i+1 >= len(flags) {
					return nil, nil, fmt.Errorf("%s needs an operand", f)
				}
				i++
				linkerLike = append(linkerLike, flags[i])
			}
			continue
		}
		compile = append(compile, f)
	}
	return compile, linkerLike, nil
}

// buildArchive compiles each input to an object the embedder links: comp-dir is pinned so two builds agree,
// -ffunction/-fdata-sections keeps the embedder's --gc-sections effective; hosted mobile archives stay PIC with libc headers.
func buildArchive(o buildconfig.CompilerOptions, cc, args, inputs []string, dir, out string, env []string, stderr io.Writer, stripDebug, hosted bool) (bool, error) {
	var objs []string
	for i, in := range inputs {
		if filepath.Ext(in) == ".o" {
			// The Zig runtime object arrives already compiled for this target.
			// A COFF reproducible build must still apply the same strip to every
			// member, so the reproducible archive is the plain one stripped.
			if stripDebug {
				if err := object.StripCOFFDebug(in); err != nil {
					return false, err
				}
			}
			objs = append(objs, in)
			continue
		}
		rel, err := link.PinnedInput(o, dir, in)
		if err != nil {
			return false, err
		}
		obj := fmt.Sprintf("obj%d.o", i)
		cargs := append([]string{}, args...)
		if hosted {
			cargs = append(cargs, `-DKG_DEFAULT=__attribute__((visibility("hidden")))`, "-fPIC", "-ffunction-sections", "-fdata-sections", "-fdebug-compilation-dir=.")
		} else {
			cargs = append(cargs, "-ffreestanding", "-fno-stack-protector", "-ffunction-sections", "-fdata-sections", "-fdebug-compilation-dir=.")
		}
		if hidesRuntimeSymbols(in) || (hosted && filepath.Base(in) == "kigumi_shim.c") {
			cargs = append(cargs, "-fvisibility=hidden")
		}
		cargs = append(append(cargs, link.PrefixMapFlag(o)...), "-c", "-o", obj, rel)
		cmd := exec.Command(cc[0], cargs...)
		cmd.Dir = dir
		cmd.Stderr = stderr
		if env != nil {
			cmd.Env = env
		}
		if err := cmd.Run(); err != nil {
			return false, fmt.Errorf("compile %s: %w", filepath.Base(in), err)
		}
		if stripDebug {
			// CodeView names zig's temp cache object, so only an object without its debug sections is
			// byte-stable; compiling it as the plain build does keeps every other byte identical.
			if err := object.StripCOFFDebug(filepath.Join(dir, obj)); err != nil {
				return false, err
			}
		}
		objs = append(objs, obj)
	}
	ar, err := link.Archiver(o, cc)
	if err != nil {
		return false, err
	}
	return artifact.Publish(out, func(staged string) error {
		absStaged, err := o.Abs(staged)
		if err != nil {
			return err
		}
		// rcsD: D zeroes member timestamp/uid/gid, so archives of the same
		// objects are byte-identical across runs and machines.
		cmd := exec.Command(ar[0], append(append(ar[1:], "rcsD", absStaged), objs...)...)
		cmd.Dir = dir
		cmd.Stderr = stderr
		if env != nil {
			cmd.Env = env
		}
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("archive failed: %w", err)
		}
		return nil
	})
}

// hidesRuntimeSymbols: the C runtime inside an archive keeps its symbols private to the library, so
// two libraries in one symbol scope do not share one runtime; rt_sys_weak.c holds the override points.
func hidesRuntimeSymbols(in string) bool {
	base := filepath.Base(in)
	return strings.HasPrefix(base, "rt_") && filepath.Ext(base) == ".c" && base != "rt_sys_weak.c"
}
