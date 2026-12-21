// Command helium is the Helium server and its administration CLI.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ArgonHC/Helium/server/internal/app"
	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/audit"
	"github.com/ArgonHC/Helium/server/internal/auth"
	"github.com/ArgonHC/Helium/server/internal/certs"
	"github.com/ArgonHC/Helium/server/internal/config"
	"github.com/ArgonHC/Helium/server/internal/db"
	"github.com/ArgonHC/Helium/server/internal/store"
	"github.com/ArgonHC/Helium/server/internal/version"
)

// Exit codes.
const (
	exitOK     = 0
	exitError  = 1
	exitUsage  = 2
	exitExists = 3
)

const usage = `Usage: helium <command> [arguments]

Commands:
  serve                          run the HTTP API and background workers
  migrate up                     apply all pending database migrations
  migrate down N                 roll back N migrations
  migrate version                print the current schema version
  healthcheck                    exit 0 if the local server is healthy
  domain                         print the domain in use (HELIUM_DOMAIN or the
                                 domain set in the admin panel)
  domain reset                   forget the domain set in the admin panel; the
                                 next start uses HELIUM_DOMAIN from .env again
  admin create --username U [--email E] [--display-name N] [--role R] --password-stdin
                                 create a user (exit code 3 if it exists)
  admin reset-password --username U --password-stdin
                                 set a new password and sign the user out
  admin disable-mfa --username U remove all second factors of a user
  audit verify                   verify the audit log hash chain
  version                        print version information
`

func main() {
	os.Exit(run(os.Args[1:]))
}

func newLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: config.LogLevelFromEnv()}))
}

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return exitUsage
	}
	switch args[0] {
	case "serve":
		return cmdServe()
	case "migrate":
		return cmdMigrate(args[1:])
	case "healthcheck":
		return cmdHealthcheck()
	case "domain":
		return cmdDomain(args[1:])
	case "admin":
		return cmdAdmin(args[1:])
	case "audit":
		return cmdAudit(args[1:])
	case "version", "--version", "-v":
		fmt.Printf("helium %s (commit %s, built %s)\n", version.Version, version.Commit, version.BuildDate)
		return exitOK
	case "help", "--help", "-h":
		fmt.Print(usage)
		return exitOK
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", args[0], usage)
		return exitUsage
	}
}

func fail(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "error: "+format+"\n", a...)
	return exitError
}

// ---------------------------------------------------------------------------
// serve
// ---------------------------------------------------------------------------

func cmdServe() int {
	log := newLogger()
	slog.SetDefault(log)
	cfg, err := config.Load()
	if err != nil {
		log.Error("invalid configuration", "error", err)
		return exitError
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	a, err := app.New(ctx, cfg, log)
	if err != nil {
		log.Error("startup failed", "error", err)
		return exitError
	}
	err = a.Serve(ctx)
	a.Close()
	if errors.Is(err, app.ErrRestart) {
		// A domain change: start again in place (same process id, so
		// Docker and systemd keep supervising it).
		stop()
		log.Info("restarting")
		if err := reexec(); err != nil {
			log.Error("restart failed, exiting so that the supervisor restarts the server", "error", err)
			return exitError
		}
	}
	if err != nil {
		log.Error("server failed", "error", err)
		return exitError
	}
	return exitOK
}

// ---------------------------------------------------------------------------
// domain
// ---------------------------------------------------------------------------

// cmdDomain prints the domain the server uses; scripts/update.sh copies it
// into .env after a domain change in the admin panel.
func cmdDomain(args []string) int {
	switch {
	case len(args) == 1 && args[0] == "reset":
		return withApp(func(ctx context.Context, a *app.App) int {
			ch, err := certs.ResetDomain(ctx, a.Store)
			if err != nil {
				return fail("%v", err)
			}
			if ch == nil {
				fmt.Printf("no domain was set in the admin panel; the server uses HELIUM_DOMAIN=%s\n", a.Config.EnvDomain)
				return exitOK
			}
			a.Audit.Log(ctx, audit.Event{Action: "server.domain_reset", Outcome: audit.Success, TargetType: "domain", TargetID: a.Config.EnvDomain,
				Metadata: map[string]any{"from": ch.Domain, "to": a.Config.EnvDomain, "source": "cli"}})
			fmt.Printf("forgot the domain %s; restart the server to use HELIUM_DOMAIN=%s again\n", ch.Domain, a.Config.EnvDomain)
			return exitOK
		})
	case len(args) > 0:
		fmt.Fprint(os.Stderr, usage)
		return exitUsage
	}
	env := strings.ToLower(strings.TrimSpace(os.Getenv("HELIUM_DOMAIN")))
	if env == "" {
		return fail("HELIUM_DOMAIN is not set")
	}
	url, err := config.DatabaseURLFromEnv()
	if err != nil {
		return fail("%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := db.Open(ctx, url, 2)
	if err != nil {
		return fail("%v", err)
	}
	defer pool.Close()
	domain, _, err := certs.EffectiveDomain(ctx, store.New(pool), env)
	if err != nil {
		return fail("%v", err)
	}
	fmt.Println(domain)
	return exitOK
}

// ---------------------------------------------------------------------------
// migrate
// ---------------------------------------------------------------------------

func cmdMigrate(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return exitUsage
	}
	url, err := config.DatabaseURLFromEnv()
	if err != nil {
		return fail("%v", err)
	}
	if err := waitForDatabase(url); err != nil {
		return fail("%v", err)
	}
	switch args[0] {
	case "up":
		v, err := db.MigrateUp(url)
		if err != nil {
			return fail("migration failed: %v", err)
		}
		fmt.Printf("schema at version %d\n", v)
	case "down":
		if len(args) != 2 {
			return fail("usage: helium migrate down N")
		}
		n, err := strconv.Atoi(args[1])
		if err != nil || n < 1 {
			return fail("N must be a positive number")
		}
		v, err := db.MigrateDown(url, n)
		if err != nil {
			return fail("rollback failed: %v", err)
		}
		fmt.Printf("schema at version %d\n", v)
	case "version":
		v, dirty, err := db.MigrationVersion(url)
		if err != nil {
			return fail("%v", err)
		}
		suffix := ""
		if dirty {
			suffix = " (dirty)"
		}
		fmt.Printf("%d%s\n", v, suffix)
	default:
		fmt.Fprintf(os.Stderr, "unknown migrate command %q\n", args[0])
		return exitUsage
	}
	return exitOK
}

// waitForDatabase retries the connection for up to a minute (the database
// container may still be starting).
func waitForDatabase(url string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 70*time.Second)
	defer cancel()
	pool, err := db.Open(ctx, url, 2)
	if err != nil {
		return err
	}
	pool.Close()
	return nil
}

// ---------------------------------------------------------------------------
// healthcheck
// ---------------------------------------------------------------------------

func cmdHealthcheck() int {
	addr := config.HTTPAddrFromEnv()
	_, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		port = "8080"
	}
	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/api/health")
	if err != nil {
		fmt.Fprintln(os.Stderr, "unhealthy:", err)
		return exitError
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "unhealthy: status", resp.StatusCode)
		return exitError
	}
	return exitOK
}

// ---------------------------------------------------------------------------
// admin
// ---------------------------------------------------------------------------

// readPassword reads one line from stdin.
func readPassword() (string, error) {
	r := bufio.NewReader(io.LimitReader(os.Stdin, 4096))
	line, err := r.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return "", errors.New("no password on stdin")
	}
	return line, nil
}

// cliContext marks audit entries written by the CLI.
func cliContext(ctx context.Context) context.Context {
	return audit.WithActor(ctx, audit.Actor{Username: "cli", UserAgent: "helium-cli"})
}

func withApp(fn func(ctx context.Context, a *app.App) int) int {
	log := newLogger()
	cfg, err := config.Load()
	if err != nil {
		return fail("invalid configuration: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	a, err := app.New(ctx, cfg, log)
	if err != nil {
		return fail("%v", err)
	}
	defer a.Close()
	return fn(cliContext(ctx), a)
}

func describe(err error) string {
	if e, ok := apperr.As(err); ok {
		if e.Field != "" {
			return e.Field + ": " + e.Message
		}
		return e.Message
	}
	return err.Error()
}

func cmdAdmin(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return exitUsage
	}
	fs := flag.NewFlagSet("admin "+args[0], flag.ContinueOnError)
	username := fs.String("username", "", "user name")
	email := fs.String("email", "", "e-mail address")
	displayName := fs.String("display-name", "", "display name")
	role := fs.String("role", "user", "role name or built-in key (administrator, moderator, user, guest)")
	passwordStdin := fs.Bool("password-stdin", false, "read the password from standard input")
	if err := fs.Parse(args[1:]); err != nil {
		return exitUsage
	}
	if *username == "" {
		return fail("--username is required")
	}

	switch args[0] {
	case "create":
		if !*passwordStdin {
			return fail("--password-stdin is required")
		}
		password, err := readPassword()
		if err != nil {
			return fail("%v", err)
		}
		return withApp(func(ctx context.Context, a *app.App) int {
			if _, err := a.Store.GetUserByLogin(ctx, *username); err == nil {
				fmt.Fprintf(os.Stderr, "user %q already exists\n", *username)
				return exitExists
			} else if !errors.Is(err, store.ErrNotFound) {
				return fail("%v", err)
			}
			r, err := a.Store.GetRoleBySystemKey(ctx, strings.ToLower(*role))
			if errors.Is(err, store.ErrNotFound) {
				r, err = a.Store.GetRoleByName(ctx, *role)
			}
			if err != nil {
				return fail("unknown role %q", *role)
			}
			u, err := a.Auth.CreateUser(ctx, auth.CreateUserInput{
				Username: *username, Email: *email, DisplayName: *displayName, Password: password,
				RoleIDs: []string{r.ID}, IsGuest: r.SystemKey != nil && *r.SystemKey == "guest",
			})
			if err != nil {
				if e, ok := apperr.As(err); ok && e.Code == "username_taken" {
					fmt.Fprintf(os.Stderr, "user %q already exists\n", *username)
					return exitExists
				}
				return fail("%s", describe(err))
			}
			fmt.Printf("created user %s (%s) with role %s\n", u.Username, u.ID, r.Name)
			return exitOK
		})
	case "reset-password":
		if !*passwordStdin {
			return fail("--password-stdin is required")
		}
		password, err := readPassword()
		if err != nil {
			return fail("%v", err)
		}
		return withApp(func(ctx context.Context, a *app.App) int {
			u, err := a.Store.GetUserByLogin(ctx, *username)
			if err != nil {
				return fail("user %q not found", *username)
			}
			if err := a.Auth.SetPasswordAdmin(ctx, u, password); err != nil {
				return fail("%s", describe(err))
			}
			a.Audit.Log(ctx, audit.Event{Action: "user.password.reset", TargetType: "user", TargetID: u.ID,
				Metadata: map[string]any{"username": u.Username, "source": "cli"}})
			fmt.Printf("password of %s changed; all sessions were signed out\n", u.Username)
			return exitOK
		})
	case "disable-mfa":
		return withApp(func(ctx context.Context, a *app.App) int {
			u, err := a.Store.GetUserByLogin(ctx, *username)
			if err != nil {
				return fail("user %q not found", *username)
			}
			if err := a.Auth.ResetMFA(ctx, u); err != nil {
				return fail("%s", describe(err))
			}
			fmt.Printf("removed all second factors of %s; the user must enrol again if MFA is required\n", u.Username)
			return exitOK
		})
	default:
		fmt.Fprintf(os.Stderr, "unknown admin command %q\n", args[0])
		return exitUsage
	}
}

// ---------------------------------------------------------------------------
// audit
// ---------------------------------------------------------------------------

func cmdAudit(args []string) int {
	if len(args) != 1 || args[0] != "verify" {
		fmt.Fprint(os.Stderr, usage)
		return exitUsage
	}
	url, err := config.DatabaseURLFromEnv()
	if err != nil {
		return fail("%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	pool, err := db.Open(ctx, url, 2)
	if err != nil {
		return fail("%v", err)
	}
	defer pool.Close()
	broken, total, err := store.New(pool).VerifyAudit(ctx)
	if err != nil {
		return fail("%v", err)
	}
	if broken != nil {
		fmt.Printf("audit log INVALID: chain broken at entry %d (%d entries checked)\n", *broken, total)
		return exitError
	}
	fmt.Printf("audit log valid (%d entries)\n", total)
	return exitOK
}
