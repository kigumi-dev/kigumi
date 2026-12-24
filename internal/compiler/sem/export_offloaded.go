package sem

// OffloadingCallbackKeys are the std fns whose fn argument runs on a provider worker; their block fact comes from the registry row.
func OffloadingCallbackKeys() []string {
	var out []string
	for k := range offloadingCallbacks {
		out = append(out, k)
	}
	return out
}
