package build

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"kigumi/internal/toolchain/driver"
)

func nativeLines(reports map[string]driver.BuildReport) []string {
	var lines []string
	for _, name := range slices.Sorted(maps.Keys(reports)) {
		for _, input := range reports[name].NativeInputs {
			value := input.Path
			if input.Kind == "link" {
				var flags []string
				if input.Search != "" {
					flags = append(flags, "-L"+input.Search)
				}
				if input.Library != "" {
					flags = append(flags, "-l"+input.Library)
				}
				value = strings.Join(flags, " ")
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
