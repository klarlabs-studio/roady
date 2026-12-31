package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"gopkg.in/yaml.v3"
)

// An initiative reads other repositories. Their files are untrusted: each is
// read once, with a limit, links are not followed, no command runs there and
// nothing is written.

const (
	checkoutFileLimit = 16 << 20
	checkoutLogLimit  = 64 << 20
	smallGitLimit     = 1 << 20
)

// Checkout is what was read from another repository.
type Checkout struct {
	root, main, remote string
	plan               *planning.Plan
	catalog            *planning.ProjectCatalog
	events             []domain.Event
	state              []byte
}

// Root is the folder it was read from.
func (c *Checkout) Root() string { return c.root }

// Main is the same folder in the main checkout, or "" when Root is in it.
func (c *Checkout) Main() string { return c.main }

// Remote is the repository's remote as RemoteKey writes it.
func (c *Checkout) Remote() string { return c.remote }

func (c *Checkout) LoadPlan() (*planning.Plan, error)               { return c.plan, nil }
func (c *Checkout) LoadProjects() (*planning.ProjectCatalog, error) { return c.catalog, nil }

func (c *Checkout) LoadEventsStrict() ([]domain.Event, error) {
	return append([]domain.Event(nil), c.events...), nil
}

// LoadStateWithWorkCount reports lost state as the repository's own reader does.
func (c *Checkout) LoadStateWithWorkCount(taskEvents int) (*planning.ExecutionState, error) {
	if c.state == nil {
		if taskEvents > 0 {
			return nil, &planning.StateMissingError{TaskEvents: taskEvents}
		}
		return planning.NewExecutionState("unknown"), nil
	}
	var s planning.ExecutionState
	if err := json.Unmarshal(c.state, &s); err != nil {
		return nil, fmt.Errorf("%s cannot be read", StateFile)
	}
	return &s, nil
}

func (c *Checkout) LoadState() (*planning.ExecutionState, error) {
	n := 0
	for _, e := range c.events {
		if id, _ := e.Metadata["task_id"].(string); id != "" && strings.HasPrefix(e.Action, "task.") {
			n++
		}
	}
	return c.LoadStateWithWorkCount(n)
}

// readBounded reads an ordinary file under root, or returns nil when there is
// none. A link or a pipe is not one.
func readBounded(root *os.Root, name string, limit int64) ([]byte, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s cannot be read", name)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not an ordinary file", name)
	}
	// It may be another one by now, so do not wait for a pipe, and look again.
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("%s cannot be read", name)
	}
	defer func() { _ = f.Close() }()
	if info, err = f.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not an ordinary file", name)
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("%s is too large", name)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, fmt.Errorf("%s cannot be read", name)
	}
	if data == nil {
		data = []byte{}
	}
	return data, nil
}

// ReadCheckout reads the plan of the repository in dir. Its errors say what is
// wrong and never quote a file.
func ReadCheckout(dir string) (*Checkout, error) {
	return readCheckout(dir, func(string) {})
}

// folderGone says there is nothing at the folder any more. It is fs.ErrNotExist.
type folderGone struct{}

func (folderGone) Error() string        { return "the folder is not there" }
func (folderGone) Is(target error) bool { return target == fs.ErrNotExist }

// checkoutError is a folder whose repository is known and whose plan cannot be
// read. The remote tells a damaged clone from another repository.
type checkoutError struct {
	remote string
	err    error
}

func (e *checkoutError) Error() string  { return e.err.Error() }
func (e *checkoutError) Unwrap() error  { return e.err }
func (e *checkoutError) Remote() string { return e.remote }

// readCheckout tells read which plan file it has just read; tests write there.
func readCheckout(dir string, after func(name string)) (*Checkout, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	abs = canonical(abs)
	switch info, err := os.Stat(abs); {
	case errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || (err == nil && !info.IsDir()):
		return nil, folderGone{}
	case err != nil:
		return nil, errors.New("the folder cannot be read")
	}
	root, err := os.OpenRoot(abs)
	if err != nil {
		return nil, errors.New("the folder cannot be read")
	}
	defer func() { _ = root.Close() }()
	c := &Checkout{root: abs}
	git, err := c.readRemote(abs)
	if err != nil {
		return nil, err
	}
	if err := c.readFiles(root, git, after); err != nil {
		return nil, &checkoutError{remote: c.remote, err: err}
	}
	return c, nil
}

// readFiles reads the plan and its log from the repository in root.
func (c *Checkout) readFiles(root *os.Root, git gitPlace, after func(name string)) error {
	if info, err := root.Lstat(RoadyDir); err != nil {
		return errors.New("the folder has no plan")
	} else if !info.IsDir() {
		return fmt.Errorf("%s is a link or a file: roady reads another repository only from a directory in it", RoadyDir)
	}
	read := func(name string, limit int64) ([]byte, error) {
		data, err := readBounded(root, filepath.Join(RoadyDir, name), limit)
		after(name)
		return data, err
	}

	// The log is read first, the plan and the state after it. An update's
	// window ends with the newest entry read, and a writer saves a file before
	// it logs the change: read this way round, whatever the log tells of is in
	// the plan. The other way, a task added in between would be in the window
	// and not in the plan, and no update would ever report it.
	data, err := read(EventsFile, checkoutLogLimit)
	if err != nil {
		return err
	}
	events, ledgers, err := readAdoptedLog(data, true, true)
	if err != nil {
		return fmt.Errorf("%s cannot be read", EventsFile)
	}
	projectAdoptedEvents(events, ledgers)
	c.events = events
	data, err = read(PlanFile, checkoutFileLimit)
	if err != nil {
		return err
	}
	if data == nil {
		return errors.New("the folder has no plan")
	}
	c.plan = &planning.Plan{}
	if err := json.Unmarshal(data, c.plan); err != nil {
		return fmt.Errorf("%s cannot be read", PlanFile)
	}
	var extras *taskExtras
	if data, err = read(TasksFile, checkoutFileLimit); err != nil {
		return err
	} else if data != nil {
		if extras, err = parseTaskExtras(data); err != nil {
			return fmt.Errorf("%s cannot be read by this roady", TasksFile)
		}
	}
	if err := attachTaskExtras(c.plan, extras); err != nil {
		return fmt.Errorf("%s cannot be read by this roady", TasksFile)
	}
	if err := cleanTasks(c.plan); err != nil {
		return err
	}
	if data, err = read(ProjectsFile, checkoutFileLimit); err != nil {
		return err
	}
	if c.catalog, err = parseProjects(data); err != nil {
		return fmt.Errorf("%s cannot be read by this roady", ProjectsFile)
	}
	if err := c.readState(c.root, git); err != nil {
		return err
	}
	if c.state == nil {
		if c.state, err = read(StateFile, checkoutFileLimit); err != nil {
			return err
		}
	}
	return nil
}

// hidden are the characters that can act on a terminal or hide what a text
// says.
func hidden(r rune) bool {
	return unicode.IsControl(r) || (unicode.Is(unicode.Cf, r) && r != '\u200c' && r != '\u200d')
}

// cleanTasks makes the texts of another repository's plan safe to show. An id
// roady wrote has nothing of that in it, so a plan with one is refused.
func cleanTasks(plan *planning.Plan) error {
	clean := func(s string) string {
		return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
			if hidden(r) && !unicode.IsSpace(r) {
				return -1
			}
			return r
		}, s)), " ")
	}
	for i := range plan.Tasks {
		t := &plan.Tasks[i]
		for _, id := range append([]string{t.ID}, t.DependsOn...) {
			if strings.ContainsFunc(id, hidden) {
				return fmt.Errorf("%s has a task id with control characters", PlanFile)
			}
		}
		t.Title, t.Description, t.MadeFrom = clean(t.Title), clean(t.Description), clean(t.MadeFrom)
		t.Source.Doc = clean(t.Source.Doc) // shown as imported_from
	}
	return nil
}

// gitDirOf finds the git directory the folders above dir share, reading only
// small ordinary files. It returns the top of the worktree too.
func gitDirOf(dir string) (common, top string, ok bool, err error) {
	for d := dir; ; d = filepath.Dir(d) {
		info, statErr := os.Lstat(filepath.Join(d, ".git"))
		if statErr == nil {
			dotgit := filepath.Join(d, ".git")
			if info.IsDir() {
				return dotgit, d, true, nil
			}
			line, err := readIn(d, ".git")
			gitdir, found := strings.CutPrefix(strings.TrimSpace(string(line)), "gitdir:")
			if err != nil || !found {
				return "", "", false, errors.New(".git cannot be read")
			}
			if gitdir = strings.TrimSpace(gitdir); !filepath.IsAbs(gitdir) {
				gitdir = filepath.Join(d, gitdir)
			}
			raw, err := readIn(gitdir, "commondir")
			if err != nil {
				return "", "", false, err
			}
			if raw == nil {
				return canonical(gitdir), d, true, nil
			}
			common := strings.TrimSpace(string(raw))
			if !filepath.IsAbs(common) {
				common = filepath.Join(gitdir, common)
			}
			return canonical(common), d, true, nil
		}
		if parent := filepath.Dir(d); parent == d {
			return "", "", false, nil
		}
	}
}

// readIn reads a small file in dir, or nil when there is none.
func readIn(dir, name string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("%s cannot be read", name)
	}
	defer func() { _ = root.Close() }()
	return readBounded(root, name, smallGitLimit)
}

// gitPlace is where a folder is in its repository; the zero value is none.
type gitPlace struct{ common, rel string }

// readRemote adds what git says of the folder: the remote and the main
// checkout.
func (c *Checkout) readRemote(dir string) (gitPlace, error) {
	var none gitPlace
	common, top, ok, err := gitDirOf(dir)
	if err != nil || !ok {
		return none, err
	}
	config, err := readIn(common, "config")
	if err != nil {
		return none, fmt.Errorf("the git configuration: %w", err)
	}
	address, err := remoteAddress(string(config))
	if err != nil {
		return none, err
	}
	if c.remote, err = RemoteKey(address); err != nil {
		return none, err
	}
	rel, err := filepath.Rel(top, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return none, nil
	}
	if main := filepath.Dir(common); filepath.Base(common) == ".git" && main != top {
		c.main = filepath.Join(main, rel)
	}
	return gitPlace{common: common, rel: rel}, nil
}

// readState reads the state the worktrees share, unless the policy says no.
func (c *Checkout) readState(dir string, git gitPlace) error {
	if git.common == "" {
		return nil
	}
	policy, err := readIn(dir, filepath.Join(RoadyDir, PolicyFile))
	if err != nil {
		return err
	}
	var cfg struct {
		SharedState *bool `yaml:"shared_state"`
	}
	if policy != nil && yaml.Unmarshal(policy, &cfg) != nil {
		return fmt.Errorf("%s cannot be read", PolicyFile)
	}
	if cfg.SharedState != nil && !*cfg.SharedState {
		return nil
	}
	shared := filepath.Join(SharedStateDir, git.rel, RoadyDir, StateFile)
	root, err := os.OpenRoot(git.common)
	if err != nil {
		return errors.New("the git directory cannot be read")
	}
	defer func() { _ = root.Close() }()
	c.state, err = readBounded(root, shared, checkoutFileLimit)
	return err
}

var remoteSection = regexp.MustCompile(`^\[\s*(?i:remote)\s+"((?:[^"\\]|\\.)*)"\s*\]`)

// remoteAddress is the url of origin, or of the only remote, in a git
// configuration file, or "" without one. git is not run: a repository's
// configuration can make git run programs.
func remoteAddress(config string) (string, error) {
	urls := map[string]string{}
	remote := ""
	for line := range strings.SplitSeq(config, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			remote = ""
			m := remoteSection.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			remote = m[1]
			line = strings.TrimSpace(line[len(m[0]):])
		}
		key, value, found := strings.Cut(line, "=")
		if remote == "" || !found || !strings.EqualFold(strings.TrimSpace(key), "url") {
			continue
		}
		if _, seen := urls[remote]; !seen {
			urls[remote] = configValue(value)
		}
	}
	if address, ok := urls["origin"]; ok {
		return address, nil
	}
	if len(urls) > 1 {
		return "", errors.New("there are several remotes and none is called origin")
	}
	for _, address := range urls {
		return address, nil
	}
	return "", nil
}

// configValue undoes git's quoting and drops a comment after the value.
func configValue(raw string) string {
	var b strings.Builder
	quoted, escaped := false, false
	for _, r := range strings.TrimSpace(raw) {
		switch {
		case escaped:
			b.WriteRune(r)
			escaped = false
		case r == '\\':
			escaped = true
		case r == '"':
			quoted = !quoted
		case !quoted && (r == '#' || r == ';'):
			return strings.TrimSpace(b.String())
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

var (
	remoteHost  = regexp.MustCompile(`^([a-z0-9_-]+(\.[a-z0-9_-]+)*\.?|\[[0-9a-f:.]+\])(:[0-9]{1,5})?$`)
	defaultPort = map[string]string{"ssh": "22", "git+ssh": "22", "https": "443", "http": "80", "git": "9418"}
)

var errUnclearRemote = errors.New("the address of the remote is not one roady can tell apart from a password: change it with `git remote set-url`")

// RemoteKey writes a remote's address so that its ssh and https forms are the
// same repository: host and path, without scheme, user, password, query, a
// default port or ".git". It returns "" for no remote and for a path that only
// says something from inside the clone. No error repeats the address.
func RemoteKey(address string) (string, error) {
	key, err := remoteKey(address)
	// The key is shown. A direction mark can be written as %E2%80%AE.
	if err == nil && (!utf8.ValidString(key) || strings.ContainsFunc(key, hidden)) {
		return "", errUnclearRemote
	}
	return key, err
}

func remoteKey(address string) (string, error) {
	if address == "" {
		return "", nil
	}
	if len(address) > 4096 || strings.ContainsFunc(address, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return "", errUnclearRemote
	}
	if rest, ok := strings.CutPrefix(address, "file://"); ok {
		address = rest
	}
	if filepath.IsAbs(address) {
		return path.Clean(filepath.ToSlash(address)), nil
	}
	var host, rest, port string
	if scheme, after, isURL := strings.Cut(address, "://"); isURL {
		after, _, _ = strings.Cut(after, "#")
		after, _, _ = strings.Cut(after, "?")
		host, rest, _ = strings.Cut(after, "/")
		host = host[strings.LastIndex(host, "@")+1:]
		port = defaultPort[strings.ToLower(scheme)]
	} else {
		if localAndRelative(address) {
			return "", nil
		}
		host, rest, _ = strings.Cut(address, ":")
		host = host[strings.LastIndex(host, "@")+1:]
		port = defaultPort["ssh"]
	}
	// An "@" further on is a password with a "/" or ":" in it, or cannot be
	// told from one.
	if strings.Contains(rest, "@") {
		return "", errUnclearRemote
	}
	host = strings.ToLower(host)
	if !remoteHost.MatchString(host) {
		return "", errUnclearRemote
	}
	host = strings.TrimSuffix(host, ":"+port)
	if decoded, err := url.PathUnescape(rest); err == nil {
		rest = decoded
	}
	rest = strings.TrimSuffix(strings.Trim(rest, "/"), ".git")
	if rest == "" || strings.ContainsFunc(rest, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return "", errUnclearRemote
	}
	return host + "/" + rest, nil
}
