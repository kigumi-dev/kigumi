package platform

func ValidCondition(condition string) bool {
	os, arch, tagged := Parse("native_" + condition + ".c")
	if !tagged {
		return false
	}
	want := os
	if arch != "" {
		if want != "" {
			want += "_"
		}
		want += arch
	}
	return condition == want
}
