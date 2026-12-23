package driver

import (
	"fmt"

	"kigumi/internal/toolchain/native/pkgconfig"
	"kigumi/internal/toolchain/policy"
)

func (m *Module) finishRecordedLibraries() error {
	for i := range m.NativeInputs {
		input := &m.NativeInputs[i]
		if input.Config == "" || input.Kind != "native" {
			continue
		}
		flags, err := pkgconfig.Flags(input.LDFlags, true)
		if err != nil {
			return err
		}
		if len(flags.Frameworks) > 0 && m.target.OS != "darwin" && m.target.OS != "ios" {
			return fmt.Errorf("recorded frameworks require a Darwin or iOS target; select the native config with when: \"darwin\" or \"ios\"")
		}
		input.Libraries = nil
		if m.target.Mobile() {
			continue
		}
		record := func(library, framework string) {
			if identity, ok := m.nativeLinkIdentity(library, framework, m.target); ok {
				input.Libraries = append(input.Libraries, NativeContent{identity.ResolvedPath, identity.Digest})
			} else {
				m.Violations = appendNativeFinding(m.Violations, policy.NativeLinkIdentityUnknownViolation(m.Name, library+framework))
			}
		}
		for _, library := range flags.Libraries {
			record(library, "")
		}
		for _, framework := range flags.Frameworks {
			record("", framework)
		}
	}
	return nil
}
