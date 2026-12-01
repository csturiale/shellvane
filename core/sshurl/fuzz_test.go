package sshurl

import "testing"

// Links come from web pages and other programs: any of them may be refused,
// none may panic.
func FuzzParse(f *testing.F) {
	for _, s := range []string{"ssh://alice@jump.example.com:2222", "sftp://a123456@10.0.0.12/var/log", "ssh://[::1]:22", "ssh://%zz@x", "ssh:///", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		Is(raw)
		Parse(raw) // must not panic
	})
}
