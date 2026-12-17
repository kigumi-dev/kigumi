package schema

import (
	"fmt"

	"kigumi/internal/base/errors"
	"kigumi/internal/cli/exit"
	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/catalog"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/tooling/doc"
)

func run(io session.IO, opts options) error {
	if opts.catalog {
		c, err := catalog.Generate(opts.session.StdRoot())
		if err != nil {
			return errors.WrapErr(err, "generate std catalog")
		}
		out, err := catalog.JSON(c)
		if err != nil {
			return err
		}
		_, err = io.Out.Write(out)
		return err
	}
	m, err := opts.session.LoadWhole(opts.target, true, io.Err)
	if err != nil {
		return err
	}
	res, err := driver.Check(m)
	if err != nil {
		return errors.WrapErr(err, "check module")
	}
	if res.HasErrors() {
		fmt.Fprint(io.Err, res.Render())
		if !opts.allowErrors {
			return exit.Code(1)
		}
	}
	if !opts.ir {
		out, err := doc.SchemaJSON(doc.Declarations(m, res, opts.attr))
		if err != nil {
			return errors.WrapErr(err, "build schema JSON")
		}
		fmt.Fprintln(io.Out, string(out))
		return nil
	}
	tgt, err := opts.session.Target()
	if err != nil {
		return &exit.ValueError{Err: err}
	}
	target := tgt.Name()
	out, err := doc.SchemaIRJSON(m, res, opts.attr, target, tgt.Profile)
	if err != nil {
		return errors.WrapErr(err, "build schema IR")
	}
	fmt.Fprintln(io.Out, string(out))
	return nil
}
