package sshcfg

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// defaultMaxIncludeDepth is used when Parse is given a non-positive maxDepth.
const defaultMaxIncludeDepth = 5

// Entry is one concrete host alias found in an OpenSSH client config.
//
// Host is the alias from the Host directive. The remaining fields are the
// effective values after merging the host's concrete blocks with global
// defaults. An option that is set nowhere is left empty; HostName and Port do
// not get implicit "alias" and "22" values here.
type Entry struct {
	Host         string
	HostName     string
	Port         string
	User         string
	IdentityFile string
	ProxyJump    string
	AuthKind     string
}

// ImportResult is the result of parsing an OpenSSH client config.
type ImportResult struct {
	Entries  []Entry
	Skipped  []string
	Warnings []string
}

// sshOptionSet tracks values and whether each one was explicitly present. It
// lets first-value-wins merging distinguish "unset" from "set to an empty
// value".
type sshOptionSet struct {
	hostName        string
	hostNameSet     bool
	port            string
	portSet         bool
	user            string
	userSet         bool
	identityFile    string
	identityFileSet bool
	proxyJump       string
	proxyJumpSet    bool
}

func (o *sshOptionSet) set(key, value string) {
	switch key {
	case "hostname":
		if !o.hostNameSet {
			o.hostName, o.hostNameSet = value, true
		}
	case "port":
		if !o.portSet {
			o.port, o.portSet = value, true
		}
	case "user":
		if !o.userSet {
			o.user, o.userSet = value, true
		}
	case "identityfile":
		if !o.identityFileSet {
			o.identityFile, o.identityFileSet = value, true
		}
	case "proxyjump":
		if !o.proxyJumpSet {
			o.proxyJump, o.proxyJumpSet = value, true
		}
	}
}

// mergeMissing copies only values not yet present in o. It implements
// first-obtained-value-wins when several blocks contribute the same option.
func (o *sshOptionSet) mergeMissing(other *sshOptionSet) {
	if !o.hostNameSet && other.hostNameSet {
		o.hostName, o.hostNameSet = other.hostName, true
	}
	if !o.portSet && other.portSet {
		o.port, o.portSet = other.port, true
	}
	if !o.userSet && other.userSet {
		o.user, o.userSet = other.user, true
	}
	if !o.identityFileSet && other.identityFileSet {
		o.identityFile, o.identityFileSet = other.identityFile, true
	}
	if !o.proxyJumpSet && other.proxyJumpSet {
		o.proxyJump, o.proxyJumpSet = other.proxyJump, true
	}
}

type sshBlockKind uint8

const (
	sshBlockGlobal sshBlockKind = iota
	sshBlockConcrete
	sshBlockSkip
)

type sshHostBlock struct {
	kind  sshBlockKind
	hosts []string
	opts  sshOptionSet
}

type sshConfigEntry struct {
	opts sshOptionSet
}

type sshConfigParser struct {
	result ImportResult

	maxDepth int
	// active contains absolute paths currently on the include stack. Removing
	// a path on return allows the same file to be included again later while
	// still rejecting cycles.
	active map[string]bool

	current *sshHostBlock
	globals sshOptionSet
	entries map[string]*sshConfigEntry
	order   []string
	skipped map[string]bool
}

func newSSHConfigParser(maxDepth int) *sshConfigParser {
	if maxDepth <= 0 {
		maxDepth = defaultMaxIncludeDepth
	}
	return &sshConfigParser{
		maxDepth: maxDepth,
		active:   make(map[string]bool),
		// OpenSSH options before the first Host block are global defaults.
		current: &sshHostBlock{kind: sshBlockGlobal},
		entries: make(map[string]*sshConfigEntry),
		skipped: make(map[string]bool),
	}
}

// ParseFile parses an OpenSSH client config file. It uses the default include
// recursion limit of five.
func ParseFile(path string) (ImportResult, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return ImportResult{}, err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return ImportResult{}, err
	}

	p := newSSHConfigParser(defaultMaxIncludeDepth)
	p.active[abs] = true
	p.parseData(data, filepath.Dir(abs), 0)
	delete(p.active, abs)
	return p.finish(), nil
}

// Parse parses OpenSSH client config data. baseDir is the directory used for
// relative Include patterns; maxDepth limits include nesting (root is depth 0)
// and a non-positive value selects the default of five.
func Parse(data []byte, baseDir string, maxDepth int) (ImportResult, error) {
	if baseDir == "" {
		baseDir = "."
	}
	abs, err := filepath.Abs(baseDir)
	if err != nil {
		return ImportResult{}, err
	}
	p := newSSHConfigParser(maxDepth)
	p.parseData(data, abs, 0)
	return p.finish(), nil
}

func (p *sshConfigParser) parseData(data []byte, dir string, depth int) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	lines := strings.Split(string(data), "\n")
	for _, raw := range lines {
		raw = strings.TrimSuffix(raw, "\r")
		key, args, ok := sshParseDirectiveLine(raw)
		if !ok {
			continue
		}
		switch strings.ToLower(key) {
		case "host":
			p.finishBlock()
			p.beginHostBlock(args)
		case "match":
			// Match matching is outside this parser's contract. Ending the
			// current block prevents Match options from leaking into it.
			p.finishBlock()
			p.current = &sshHostBlock{kind: sshBlockSkip}
			p.warn("Match blocks are not supported; skipped")
		case "include":
			p.expandInclude(args, dir, depth)
		case "hostname", "port", "user", "identityfile", "proxyjump":
			p.setOption(strings.ToLower(key), args)
		default:
			// Other OpenSSH options are valid but irrelevant to an import.
		}
	}
}

func (p *sshConfigParser) beginHostBlock(patterns []string) {
	if len(patterns) == 0 {
		p.current = &sshHostBlock{kind: sshBlockSkip}
		p.warn("Host directive has no patterns; skipped")
		return
	}

	var hosts []string
	seen := make(map[string]bool)
	hasGlobalStar := false
	for _, pattern := range patterns {
		if pattern == "" {
			continue
		}
		if strings.ContainsAny(pattern, "*?!") {
			p.addSkipped(pattern)
			if pattern == "*" {
				hasGlobalStar = true
			}
			continue
		}
		if !seen[pattern] {
			seen[pattern] = true
			hosts = append(hosts, pattern)
		}
	}

	switch {
	case len(hosts) > 0:
		p.current = &sshHostBlock{kind: sshBlockConcrete, hosts: hosts}
	case hasGlobalStar:
		p.current = &sshHostBlock{kind: sshBlockGlobal}
	default:
		p.current = &sshHostBlock{kind: sshBlockSkip}
	}
}

func (p *sshConfigParser) setOption(key string, args []string) {
	if len(args) == 0 {
		p.warn(fmt.Sprintf("%s directive has no value", key))
		return
	}
	value := strings.Join(args, " ")
	if value == "" {
		p.warn(fmt.Sprintf("%s directive has no value", key))
		return
	}
	if key == "identityfile" {
		expanded, err := sshExpandTilde(value)
		if err != nil {
			p.warn(fmt.Sprintf("IdentityFile %q: %v", value, err))
		} else {
			value = expanded
		}
	}
	if p.current == nil {
		p.current = &sshHostBlock{kind: sshBlockGlobal}
	}
	p.current.opts.set(key, value)
}

func (p *sshConfigParser) expandInclude(patterns []string, dir string, depth int) {
	if len(patterns) == 0 {
		p.warn("Include directive has no paths")
		return
	}
	for _, raw := range patterns {
		if raw == "" {
			continue
		}
		if depth+1 > p.maxDepth {
			p.warn(fmt.Sprintf("include depth limit (%d) reached while expanding %q", p.maxDepth, raw))
			continue
		}
		expanded, err := sshExpandTilde(raw)
		if err != nil {
			p.warn(fmt.Sprintf("Include %q: %v", raw, err))
			continue
		}
		pattern := expanded
		if !filepath.IsAbs(pattern) {
			pattern = filepath.Join(dir, pattern)
		}
		pattern = filepath.Clean(pattern)

		matches, err := filepath.Glob(pattern)
		if err != nil {
			p.warn(fmt.Sprintf("invalid include pattern %q: %v", raw, err))
			continue
		}
		sort.Strings(matches)
		if len(matches) == 0 {
			p.warn(fmt.Sprintf("include pattern %q matched no files", raw))
			continue
		}
		for _, match := range matches {
			p.includeFile(match, depth+1)
		}
	}
}

func (p *sshConfigParser) includeFile(path string, depth int) {
	abs, err := filepath.Abs(path)
	if err != nil {
		p.warn(fmt.Sprintf("include %q: %v", path, err))
		return
	}
	if depth > p.maxDepth {
		p.warn(fmt.Sprintf("include depth limit (%d) reached at %q", p.maxDepth, path))
		return
	}
	if p.active[abs] {
		p.warn(fmt.Sprintf("include cycle detected; skipped %q", path))
		return
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		p.warn(fmt.Sprintf("include %q: %v", path, err))
		return
	}
	p.active[abs] = true
	defer delete(p.active, abs)
	p.parseData(data, filepath.Dir(abs), depth)
}

func (p *sshConfigParser) finishBlock() {
	block := p.current
	if block == nil {
		return
	}
	switch block.kind {
	case sshBlockGlobal:
		p.globals.mergeMissing(&block.opts)
	case sshBlockConcrete:
		for _, host := range block.hosts {
			entry := p.entries[host]
			if entry == nil {
				entry = &sshConfigEntry{}
				p.entries[host] = entry
				p.order = append(p.order, host)
			}
			entry.opts.mergeMissing(&block.opts)
		}
	}
	p.current = nil
}

func (p *sshConfigParser) finish() ImportResult {
	p.finishBlock()
	for _, host := range p.order {
		opts := p.entries[host].opts
		// Concrete host values win over wildcard/global defaults; defaults
		// fill only the options the host did not set itself.
		opts.mergeMissing(&p.globals)
		entry := Entry{
			Host:         host,
			HostName:     opts.hostName,
			Port:         opts.port,
			User:         opts.user,
			IdentityFile: opts.identityFile,
			ProxyJump:    opts.proxyJump,
		}
		if entry.IdentityFile != "" {
			entry.AuthKind = "key"
		} else {
			entry.AuthKind = "agent"
		}
		p.result.Entries = append(p.result.Entries, entry)
	}
	return p.result
}

func (p *sshConfigParser) addSkipped(pattern string) {
	if !p.skipped[pattern] {
		p.skipped[pattern] = true
		p.result.Skipped = append(p.result.Skipped, pattern)
	}
}

func (p *sshConfigParser) warn(message string) {
	p.result.Warnings = append(p.result.Warnings, message)
}

func sshExpandTilde(value string) (string, error) {
	if value != "~" && !strings.HasPrefix(value, "~/") && !strings.HasPrefix(value, `~\`) {
		return value, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if value == "~" {
		return home, nil
	}
	return filepath.Join(home, value[2:]), nil
}

// sshParseDirectiveLine returns the directive key and its arguments. The
// grammar is intentionally lenient: "Key Value", "Key=Value", and
// "Key = Value" are all accepted, keys are returned unchanged, and comments
// and quotes are handled by sshSplitArgs.
func sshParseDirectiveLine(line string) (key string, args []string, ok bool) {
	s := strings.TrimSpace(line)
	if s == "" || s[0] == '#' {
		return "", nil, false
	}

	i := 0
	for i < len(s) && !sshIsConfigSpace(s[i]) && s[i] != '=' && s[i] != '#' {
		i++
	}
	if i == 0 {
		return "", nil, false
	}
	key = s[:i]
	if i >= len(s) || s[i] == '#' {
		return key, nil, true
	}

	rest := strings.TrimLeft(s[i:], " \t\r\n\v\f")
	if strings.HasPrefix(rest, "=") {
		rest = strings.TrimLeft(rest[1:], " \t\r\n\v\f")
	}
	return key, sshSplitArgs(rest), true
}

func sshIsConfigSpace(c byte) bool {
	switch c {
	case ' ', '\t', '\r', '\n', '\v', '\f':
		return true
	default:
		return false
	}
}

// sshSplitArgs tokenizes a directive's arguments. Single and double quotes
// group whitespace, and an unquoted '#' starts a trailing comment. Backslashes
// are preserved except for escaping a quote or another backslash inside
// quotes, which keeps Windows paths intact.
func sshSplitArgs(s string) []string {
	var args []string
	var current strings.Builder
	inToken := false
	var quote byte

	flush := func() {
		args = append(args, current.String())
		current.Reset()
		inToken = false
	}

	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(s) && (s[i+1] == quote || s[i+1] == '\\') {
				current.WriteByte(s[i+1])
				inToken = true
				i++
				continue
			}
			if c == quote {
				quote = 0
				inToken = true
				continue
			}
			current.WriteByte(c)
			inToken = true
			continue
		}

		switch {
		case c == '"' || c == '\'':
			quote = c
			inToken = true
		case c == '#':
			if inToken {
				flush()
			}
			return args
		case sshIsConfigSpace(c):
			if inToken {
				flush()
			}
		default:
			current.WriteByte(c)
			inToken = true
		}
	}
	if inToken {
		flush()
	}
	return args
}
