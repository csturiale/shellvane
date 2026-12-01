// Package knownhosts verifies SSH host keys against known_hosts files.
//
// Shellvane keeps its own known_hosts file and also reads the user's
// ~/.ssh/known_hosts, without ever writing to it. Unknown keys are confirmed
// by the user (trust on first use); a changed key is always refused. The
// user can then replace it (Replace), knowing why it changed: only the key
// that was refused, named by its fingerprint, can take the old one's place.
package knownhosts

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	xknownhosts "golang.org/x/crypto/ssh/knownhosts"

	"github.com/csturiale/shellvane/core/errs"
)

// Error codes returned by this package.
const (
	ErrHostKeyChanged  errs.Code = "ssh.hostKeyChanged"
	ErrHostKeyRejected errs.Code = "ssh.hostKeyRejected"
	// ErrNoChangedKey: Replace was asked for a key that no connection has
	// presented (or not in the last changedKeyTTL).
	ErrNoChangedKey errs.Code = "ssh.noChangedKey"
)

// changedKeyTTL is how long a refused key can be accepted with Replace.
const changedKeyTTL = 30 * time.Minute

type changedKey struct {
	key  ssh.PublicKey
	seen time.Time
}

// Decision is the user's answer to an unknown host key.
type Decision int

const (
	Reject     Decision = iota
	AcceptOnce          // trust for this connection only
	AcceptSave          // trust and remember
)

// UnknownKey describes a host key seen for the first time.
type UnknownKey struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	KeyType     string `json:"keyType"`
	Fingerprint string `json:"fingerprint"` // SHA256:...
}

// Confirm asks the user whether to trust an unknown key.
type Confirm func(ctx context.Context, key UnknownKey) (Decision, error)

// Store checks keys against the app file and, read-only, the user's files.
type Store struct {
	appFile   string
	userFiles []string
	mu        sync.Mutex // serializes writes to appFile

	changedMu sync.Mutex
	changed   map[string]changedKey // "host:port fingerprint" → key refused as changed
	now       func() time.Time
}

// New returns a Store that writes to appFile and also trusts userFiles.
// Missing files are fine.
func New(appFile string, userFiles ...string) *Store {
	return &Store{appFile: appFile, userFiles: userFiles, changed: map[string]changedKey{}, now: time.Now}
}

// DefaultUserFiles returns ~/.ssh/known_hosts when the home directory is known.
func DefaultUserFiles() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{filepath.Join(home, ".ssh", "known_hosts")}
}

// Callback returns an ssh.HostKeyCallback that asks confirm for unknown keys.
func (s *Store) Callback(ctx context.Context, confirm Confirm) (ssh.HostKeyCallback, error) {
	check, err := s.checker()
	if err != nil {
		return nil, err
	}
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		err := check(hostname, remote, key)
		if err == nil {
			return nil
		}
		var keyErr *xknownhosts.KeyError
		if !errors.As(err, &keyErr) {
			return err
		}
		host, port := splitHostPort(hostname)
		if len(keyErr.Want) > 0 {
			// Known host, different key: possible man-in-the-middle. The key
			// is kept for a while, so that the user who knows why it changed
			// can replace the old one with exactly this one.
			s.remember(host, port, key)
			return errs.New(ErrHostKeyChanged, errs.Params{
				"host":        host,
				"port":        port,
				"fingerprint": ssh.FingerprintSHA256(key),
				"expected":    ssh.FingerprintSHA256(keyErr.Want[0].Key),
			})
		}
		decision, err := confirm(ctx, UnknownKey{
			Host: host, Port: port, KeyType: key.Type(), Fingerprint: ssh.FingerprintSHA256(key),
		})
		if err != nil {
			return err
		}
		switch decision {
		case AcceptSave:
			return s.add(hostname, key)
		case AcceptOnce:
			return nil
		default:
			return errs.New(ErrHostKeyRejected, errs.Params{"host": host, "port": port})
		}
	}, nil
}

// Algorithms returns the host key algorithms already known for host:port, so
// the server is asked for a key type we can verify instead of whatever it
// prefers. Empty means no preference.
func (s *Store) Algorithms(host string, port int) []string {
	check, err := s.checker()
	if err != nil {
		return nil
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	// Checking a throwaway key reports every known key for the host.
	err = check(addr, &net.TCPAddr{IP: net.IPv4zero, Port: port}, probeKey)
	var keyErr *xknownhosts.KeyError
	if !errors.As(err, &keyErr) {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, k := range keyErr.Want {
		for _, alg := range algorithmsFor(k.Key.Type()) {
			if !seen[alg] {
				seen[alg] = true
				out = append(out, alg)
			}
		}
	}
	return out
}

// probeKey is a random key no host can have; checking it lists the known keys.
var probeKey = func() ssh.PublicKey {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		panic(err)
	}
	return k
}()

func (s *Store) checker() (ssh.HostKeyCallback, error) {
	var files []string
	for _, f := range append([]string{s.appFile}, s.userFiles...) {
		if _, err := os.Stat(f); err == nil {
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		return func(string, net.Addr, ssh.PublicKey) error {
			return &xknownhosts.KeyError{}
		}, nil
	}
	return xknownhosts.New(files...)
}

func (s *Store) add(hostname string, key ssh.PublicKey) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(s.appFile), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(s.appFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	line := xknownhosts.Line([]string{xknownhosts.Normalize(hostname)}, key)
	if _, err := fmt.Fprintln(f, line); err != nil {
		return err
	}
	return f.Sync()
}

func splitHostPort(hostname string) (string, int) {
	host, portStr, err := net.SplitHostPort(hostname)
	if err != nil {
		return hostname, 22
	}
	port, _ := strconv.Atoi(portStr)
	return host, port
}

// algorithmsFor maps a key type to the signature algorithms that verify it.
func algorithmsFor(keyType string) []string {
	switch keyType {
	case ssh.KeyAlgoRSA:
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}
	case ssh.CertAlgoRSAv01:
		return []string{ssh.CertAlgoRSASHA512v01, ssh.CertAlgoRSASHA256v01, ssh.CertAlgoRSAv01}
	default:
		return []string{keyType}
	}
}

func changedID(host string, port int, fingerprint string) string {
	return xknownhosts.Normalize(net.JoinHostPort(host, strconv.Itoa(port))) + " " + fingerprint
}

func (s *Store) remember(host string, port int, key ssh.PublicKey) {
	s.changedMu.Lock()
	defer s.changedMu.Unlock()
	now := s.now()
	for id, c := range s.changed {
		if now.Sub(c.seen) > changedKeyTTL {
			delete(s.changed, id)
		}
	}
	s.changed[changedID(host, port, ssh.FingerprintSHA256(key))] = changedKey{key: key, seen: now}
}

// Replace trusts the key with this fingerprint that host:port presented
// when it was refused as changed, in place of the keys Shellvane had for
// it. Keys in the user's own known_hosts are not touched (Shellvane never
// writes there); the new key is accepted all the same. stillInUserFile tells
// that the user's file still lists an old key for the host.
func (s *Store) Replace(host string, port int, fingerprint string) (stillInUserFile bool, err error) {
	id := changedID(host, port, fingerprint)
	s.changedMu.Lock()
	c, ok := s.changed[id]
	if ok && s.now().Sub(c.seen) > changedKeyTTL {
		ok = false
	}
	delete(s.changed, id)
	s.changedMu.Unlock()
	if !ok {
		return false, errs.New(ErrNoChangedKey, errs.Params{"host": host, "port": port})
	}
	addr := xknownhosts.Normalize(net.JoinHostPort(host, strconv.Itoa(port)))
	if err := s.forget(addr); err != nil {
		return false, err
	}
	if err := s.add(addr, c.key); err != nil {
		return false, err
	}
	for _, f := range s.userFiles {
		if lists(f, addr) {
			return true, nil
		}
	}
	return false, nil
}

// forget removes the lines of addr (normalized) from the app's file.
func (s *Store) forget(addr string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.appFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var kept []string
	for _, line := range strings.Split(string(data), "\n") {
		if line != "" && !lineHosts(line, addr) {
			kept = append(kept, line)
		}
	}
	out := strings.Join(kept, "\n")
	if out != "" {
		out += "\n"
	}
	tmp := s.appFile + ".tmp"
	if err := os.WriteFile(tmp, []byte(out), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.appFile)
}

// lineHosts tells whether a known_hosts line names addr (plain patterns,
// as Shellvane writes them; hashed lines are kept).
func lineHosts(line, addr string) bool {
	fields := strings.Fields(line)
	if len(fields) < 2 || strings.HasPrefix(fields[0], "#") {
		return false
	}
	hosts := fields[0]
	if strings.HasPrefix(hosts, "@") && len(fields) > 2 {
		hosts = fields[1]
	}
	for _, h := range strings.Split(hosts, ",") {
		if h == addr {
			return true
		}
	}
	return false
}

func lists(file, addr string) bool {
	data, err := os.ReadFile(file)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if lineHosts(line, addr) {
			return true
		}
	}
	return false
}
