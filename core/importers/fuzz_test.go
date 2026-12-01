package importers

import (
	"os"
	"path/filepath"
	"testing"
)

// The files people import come from other programs, other versions and
// sometimes other people: whatever they hold, an importer may refuse them
// but must not panic. Seeds are the test files; run longer with
// go test -fuzz=FuzzMobaXterm ./core/importers (one target at a time).

func fuzzFile(f *testing.F, seed string, name string, importer func(path string) (Result, error)) {
	if data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "importers", seed)); err == nil {
		f.Add(data)
	}
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		importer(path) // must not panic
	})
}

func FuzzOpenSSHConfig(f *testing.F) {
	f.Add([]byte("Host a\n  HostName 10.0.0.12\n  ProxyJump b,c\nInclude missing/*\nMatch host x\n"))
	fuzzFile(f, "openssh/config", "config", OpenSSH)
}

func FuzzMobaXterm(f *testing.F) {
	fuzzFile(f, "mobaxterm/MobaXterm.ini", "MobaXterm.ini", MobaXterm)
}

func FuzzWinSCP(f *testing.F) {
	fuzzFile(f, "winscp/WinSCP.ini", "WinSCP.ini", WinSCP)
}

func FuzzFileZilla(f *testing.F) {
	fuzzFile(f, "filezilla/sitemanager.xml", "sitemanager.xml", FileZilla)
}

func FuzzTabby(f *testing.F) {
	fuzzFile(f, "tabby/config.yaml", "config.yaml", Tabby)
}

func FuzzMRemoteNG(f *testing.F) {
	fuzzFile(f, "mremoteng/confCons.xml", "confCons.xml", MRemoteNG)
}

func FuzzPuTTYForwardings(f *testing.F) {
	f.Add("L8080=localhost:80,R2222=127.0.0.1:22,D1080,4L[::1]:5432=db:5432")
	f.Fuzz(func(t *testing.T, value string) {
		parsePuTTYForwardings(value, "s", &Result{}) // must not panic
	})
}
