package build

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"kigumi/internal/lang/diag"
	"kigumi/internal/toolchain/driver"
)

func nativeLines(reports map[string]driver.BuildReport) []string {
	var lines []string
	for _, name := range slices.Sorted(maps.Keys(reports)) {
		for _, input := range reports[name].NativeInputs {
			value := diag.ShortPath(input.Path)
			if input.Kind == "link" {
				var flags []string
				if input.Search != "" {
					flags = append(flags, "-L"+input.Search)
				}
				if input.FrameworkSearch != "" {
					flags = append(flags, "-F"+input.FrameworkSearch)
				}
				if input.Framework != "" {
					flags = append(flags, "-framework", input.Framework)
				}
				if input.Rpath != "" {
					flags = append(flags, "rpath="+input.Rpath)
				}
				if input.Library != "" {
					flags = append(flags, "-l"+input.Library)
				}
				value = strings.Join(flags, " ")
			}
			if input.Kind == "native" || input.Kind == "header" {
				value = strings.Join(append(append([]string{}, input.CFlags...), input.LDFlags...), " ")
			}
			origin := input.Package
			if origin == "" && input.Module != "" {
				origin = input.Module + " (module-wide)"
			}
			if origin == "" {
				origin = "build.kg"
			}
			prefix := ""
			if name != "" {
				prefix = name + ": "
			}
			lines = append(lines, fmt.Sprintf("%s%s %s from %s", prefix, input.Kind, value, origin))
		}
	}
	return lines
}
