package main

import (
	"context"
	"os/exec"
	goruntime "runtime"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/cornyk/object-storage-manager/internal/config"
	"github.com/cornyk/object-storage-manager/internal/i18n"
	"github.com/cornyk/object-storage-manager/internal/storage"
)

// App is bound to the frontend; its exported methods are available in
// JavaScript as window.go.main.App.<Method> and return Promises.
type App struct {
	ctx context.Context

	mu         sync.Mutex
	configPath string
	cfg        *config.Config
	clients    map[string]*storage.Client

	tasksMu sync.Mutex
	tasks   map[string]*task
	seq     int
}

// NewApp creates the application object.
func NewApp() *App {
	return &App{clients: map[string]*storage.Client{}, tasks: map[string]*task{}}
}

func (a *App) startup(ctx context.Context) { a.ctx = ctx }

// requestTimeout bounds interactive calls (listing, preview, …). Transfers run
// as tasks and are only bounded by user cancellation.
const requestTimeout = 60 * time.Second

func (a *App) reqCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(a.ctx, requestTimeout)
}

// ---------- Config ----------

// ConnInfo is the frontend view of a connection. It never contains credentials.
type ConnInfo struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Endpoint string `json:"endpoint"`
	Bucket   string `json:"bucket"`
	Prefix   string `json:"prefix"` // start folder ("" or ending in "/"); browsing stays below it
}

// State is the result of loading the config file.
type State struct {
	ConfigPath  string     `json:"configPath"`
	Created     bool       `json:"created"`
	Connections []ConnInfo `json:"connections"`
	Error       string     `json:"error"`
}

// LoadConfig locates and (re)loads the config file, creating a template on
// first start. Errors are returned in State.Error so the UI can show them.
func (a *App) LoadConfig() State {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := State{Connections: []ConnInfo{}}
	// Drop the previous config first: a broken file must not leave stale
	// connections usable behind an error message.
	a.cfg = nil
	a.clients = map[string]*storage.Client{}

	p, err := config.DefaultPath()
	if err != nil {
		st.Error = err.Error()
		return st
	}
	st.ConfigPath = p
	a.configPath = p
	if st.Created, err = config.EnsureTemplate(p); err != nil {
		st.Error = i18n.T("cfg.templatefail", err)
		return st
	}
	cfg, err := config.Load(p)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	a.cfg = cfg
	for _, c := range cfg.Connections {
		st.Connections = append(st.Connections, ConnInfo{Name: c.Name, Type: c.Type, Endpoint: c.Endpoint, Bucket: c.Bucket, Prefix: c.Prefix})
	}
	return st
}

// OpenConfig opens the config file in the system's text editor.
func (a *App) OpenConfig() error {
	a.mu.Lock()
	p := a.configPath
	a.mu.Unlock()
	if p == "" {
		return i18n.Errorf("cfg.pathunknown")
	}
	var cmd *exec.Cmd
	switch goruntime.GOOS {
	case "darwin":
		cmd = exec.Command("open", "-t", p) // -t: default text editor
	case "windows":
		cmd = exec.Command("notepad.exe", p)
	default:
		cmd = exec.Command("xdg-open", p)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // reap the child process
	return nil
}

// client returns the (cached) storage client for a connection.
func (a *App) client(name string) (*storage.Client, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cfg == nil {
		return nil, i18n.Errorf("cfg.notloaded")
	}
	if c, ok := a.clients[name]; ok {
		return c, nil
	}
	conn, err := a.cfg.Find(name)
	if err != nil {
		return nil, err
	}
	c := storage.New(conn)
	a.clients[name] = c
	return c, nil
}

// ---------- Editing connections ----------
// The app edits the same config file that can be edited by hand: only the
// changed entry is rewritten, and stored secrets never travel to the UI.

func (a *App) path() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.configPath == "" {
		return "", i18n.Errorf("cfg.pathunknown")
	}
	return a.configPath, nil
}

// GetConnection returns connection name as written in the config file, for
// the editor. Secrets are left out; HasSecret tells whether one is stored.
func (a *App) GetConnection(name string) (*config.Form, error) {
	p, err := a.path()
	if err != nil {
		return nil, err
	}
	return config.ReadForm(p, name)
}

// SaveConnection stores f, replacing connection oldName ("" adds a new one),
// and reloads the config. Empty secret fields take the stored values of
// f.SecretsFrom.
func (a *App) SaveConnection(oldName string, f config.Form) (State, error) {
	p, err := a.path()
	if err != nil {
		return State{}, err
	}
	if err := config.SaveConnection(p, oldName, f); err != nil {
		return State{}, err
	}
	return a.LoadConfig(), nil
}

// DeleteConnection removes connection name from the config file and reloads it.
func (a *App) DeleteConnection(name string) (State, error) {
	p, err := a.path()
	if err != nil {
		return State{}, err
	}
	if err := config.DeleteConnection(p, name); err != nil {
		return State{}, err
	}
	return a.LoadConfig(), nil
}

// TestConnection checks f without saving it: the bucket (and start folder)
// must be listable with these credentials. f.SecretsFrom lets an edited or
// duplicated connection be tested with its stored secret.
func (a *App) TestConnection(f config.Form) error {
	p, err := a.path()
	if err != nil {
		return err
	}
	c, err := config.Resolve(p, f)
	if err != nil {
		return err
	}
	ctx, cancel := a.reqCtx()
	defer cancel()
	return storage.New(c).Check(ctx, c.Bucket, c.Prefix)
}

// ---------- Browsing ----------

// List returns one page of the folder at prefix.
func (a *App) List(conn, bucket, prefix, token string) (*storage.Page, error) {
	c, err := a.client(conn)
	if err != nil {
		return nil, err
	}
	ctx, cancel := a.reqCtx()
	defer cancel()
	return c.List(ctx, bucket, prefix, token)
}

// CreateFolder creates a folder named name under prefix.
func (a *App) CreateFolder(conn, bucket, prefix, name string) (string, error) {
	c, err := a.client(conn)
	if err != nil {
		return "", err
	}
	ctx, cancel := a.reqCtx()
	defer cancel()
	return c.CreateFolder(ctx, bucket, prefix, name)
}

// LinkResult is a generated pre-signed URL.
type LinkResult struct {
	URL    string `json:"url"`
	Copied bool   `json:"copied"`
}

// CopyLink generates a pre-signed download URL and tries to copy it to the
// clipboard. If copying fails the URL is still returned so the user can copy
// it by hand.
func (a *App) CopyLink(conn, bucket, key string, expirySeconds int) (*LinkResult, error) {
	c, err := a.client(conn)
	if err != nil {
		return nil, err
	}
	ctx, cancel := a.reqCtx()
	defer cancel()
	u, err := c.Presign(ctx, bucket, key, time.Duration(expirySeconds)*time.Second)
	if err != nil {
		return nil, err
	}
	copied := runtime.ClipboardSetText(a.ctx, u) == nil
	return &LinkResult{URL: u, Copied: copied}, nil
}
