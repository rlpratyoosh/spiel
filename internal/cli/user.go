package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/term"

	"spiel/internal/auth"
	"spiel/internal/config"
	"spiel/internal/db"
	"spiel/internal/redisstore"
)

func runUser(ctx context.Context, args []string, stdin *os.File, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		printUserUsage(stderr)
		return 2
	}

	switch args[0] {
	case "add":
		return runUserAdd(ctx, args[1:], stdin, stdout, stderr, getenv)
	case "passwd":
		return runUserPasswd(ctx, args[1:], stdin, stdout, stderr, getenv)
	case "delete":
		return runUserDelete(ctx, args[1:], stdout, stderr, getenv)
	case "list":
		return runUserList(ctx, args[1:], stdout, stderr, getenv)
	default:
		fmt.Fprintf(stderr, "unknown user subcommand %q\n", args[0])
		printUserUsage(stderr)
		return 2
	}
}

func printUserUsage(w io.Writer) {
	fmt.Fprintln(w, "usage: spiel user <subcommand> [flags]")
	fmt.Fprintln(w, "subcommands:")
	fmt.Fprintln(w, "  add     --username <name> [--display-name <label>] [--admin]")
	fmt.Fprintln(w, "  passwd  --username <name>")
	fmt.Fprintln(w, "  delete  --username <name>")
	fmt.Fprintln(w, "  list")
}

func runUserAdd(ctx context.Context, args []string, stdin *os.File, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("user add", flag.ContinueOnError)
	fs.SetOutput(stderr)
	username := fs.String("username", "", "username (lowercase a-z, 0-9, ., _, -)")
	displayName := fs.String("display-name", "", "display name (1..64 UTF-8 chars)")
	admin := fs.Bool("admin", false, "grant admin role")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	normalized := strings.ToLower(strings.TrimSpace(*username))
	if err := auth.ValidateUsername(normalized); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	dn := strings.TrimSpace(*displayName)
	if dn == "" {
		dn = normalized
	}
	if err := auth.ValidateDisplayName(dn); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	password, err := promptConfirmedPassword(stdin, stderr, "Password: ", "Confirm password: ")
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	svc, cleanup, err := openCLIAuthService(ctx, getenv, false, true)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	defer cleanup()

	user, err := svc.AddUser(ctx, normalized, dn, password, *admin)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "created user %s (%s)\n", user.Username, user.Role)
	return 0
}

func runUserPasswd(ctx context.Context, args []string, stdin *os.File, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("user passwd", flag.ContinueOnError)
	fs.SetOutput(stderr)
	username := fs.String("username", "", "username")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	normalized := strings.ToLower(strings.TrimSpace(*username))
	if err := auth.ValidateUsername(normalized); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	password, err := promptConfirmedPassword(stdin, stderr, "New password: ", "Confirm password: ")
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	svc, cleanup, err := openCLIAuthService(ctx, getenv, true, true)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	defer cleanup()

	if _, err := svc.SetPassword(ctx, normalized, password); err != nil {
		if errors.Is(err, auth.ErrRevocationPublishFailed) {
			fmt.Fprintf(stderr, "warning: password committed, but %v\n", err)
		} else {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	}

	fmt.Fprintf(stdout, "updated password for %s\n", normalized)
	return 0
}

func runUserDelete(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("user delete", flag.ContinueOnError)
	fs.SetOutput(stderr)
	username := fs.String("username", "", "username")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	normalized := strings.ToLower(strings.TrimSpace(*username))
	if err := auth.ValidateUsername(normalized); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	svc, cleanup, err := openCLIAuthService(ctx, getenv, true, false)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	defer cleanup()

	if _, err := svc.DeleteUser(ctx, normalized); err != nil {
		if errors.Is(err, auth.ErrRevocationPublishFailed) {
			fmt.Fprintf(stderr, "warning: user deleted, but %v\n", err)
		} else {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	}

	fmt.Fprintf(stdout, "deleted user %s\n", normalized)
	return 0
}

func runUserList(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("user list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}

	svc, cleanup, err := openCLIAuthService(ctx, getenv, false, false)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	defer cleanup()

	users, err := svc.ListUsers(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	for _, u := range users {
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", u.Username, u.DisplayName, u.Role, u.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"))
	}
	return 0
}

func promptConfirmedPassword(stdin *os.File, stderr io.Writer, firstPrompt, confirmPrompt string) (string, error) {
	if stdin == nil || !term.IsTerminal(int(stdin.Fd())) {
		return "", errors.New("stdin must be a TTY terminal for password entry")
	}

	fmt.Fprint(stderr, firstPrompt)
	firstBytes, err := term.ReadPassword(int(stdin.Fd()))
	fmt.Fprintln(stderr)
	if err != nil {
		return "", fmt.Errorf("read password: %w", err)
	}
	password := string(firstBytes)
	if err := auth.ValidatePasswordLength(password); err != nil {
		return "", err
	}

	fmt.Fprint(stderr, confirmPrompt)
	confirmBytes, err := term.ReadPassword(int(stdin.Fd()))
	fmt.Fprintln(stderr)
	if err != nil {
		return "", fmt.Errorf("read password confirmation: %w", err)
	}
	if password != string(confirmBytes) {
		return "", errors.New("passwords do not match")
	}
	return password, nil
}

func openCLIAuthService(ctx context.Context, getenv func(string) string, useRedis, needHasher bool) (*auth.Service, func(), error) {
	cfg, err := config.LoadUserCLIConfig(getenv)
	if err != nil {
		return nil, nil, err
	}

	pool, err := db.Open(ctx, cfg.DatabaseURL, cfg.DBMaxConns)
	if err != nil {
		return nil, nil, fmt.Errorf("open database: %w", err)
	}
	if err := db.Migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("migrate database: %w", err)
	}

	var hasher *auth.PasswordHasher
	if needHasher {
		var hErr error
		hasher, hErr = auth.NewPasswordHasher()
		if hErr != nil {
			pool.Close()
			return nil, nil, hErr
		}
	}

	var redisClient *redisstore.Client
	var pubsub *redisstore.PubSub
	if useRedis && cfg.RedisURL != "" {
		rc, err := redisstore.Open(ctx, cfg.RedisURL)
		if err != nil {
			pool.Close()
			return nil, nil, fmt.Errorf("open redis: %w", err)
		}
		redisClient = rc
		pubsub = redisstore.NewPubSub(rc)
	}

	cleanup := func() {
		closeCLIDeps(pool, redisClient)
	}

	svc := auth.NewService(pool, hasher, pubsub, 0, true)
	return svc, cleanup, nil
}

func closeCLIDeps(pool *pgxpool.Pool, redisClient *redisstore.Client) {
	if redisClient != nil {
		_ = redisClient.Close()
	}
	if pool != nil {
		pool.Close()
	}
}
