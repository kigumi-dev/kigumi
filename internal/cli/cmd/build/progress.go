package build

import (
	"fmt"
	"io"

	"kigumi/internal/lang/diag"
	"kigumi/internal/toolchain/driver"
)

type buildProgress struct {
	out  io.Writer
	last driver.BuildStage
}

func newBuildProgress(out io.Writer) *buildProgress {
	return &buildProgress{out: out}
}

func (p *buildProgress) stage(stage driver.BuildStage) {
	if p == nil || p.out == nil || p.last == stage {
		return
	}
	p.last = stage
	icon, label := diag.IconResolve, "Resolving..."
	switch stage {
	case driver.StageBuilding:
		icon, label = diag.IconBuild, "Building..."
	case driver.StageLinking:
		icon, label = diag.IconLink, "Linking..."
	}
	if diag.PrettyFor(p.out) {
		fmt.Fprintf(p.out, "%s %s\n", diag.Cyan(icon), diag.Bold(label))
		return
	}
	fmt.Fprintln(p.out, diag.Bold(label))
}
