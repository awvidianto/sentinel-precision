package db

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
)

// Portal admin accounts. The operator's own credential lives in settings
// (auth.password_hash) and is not a row here, so /setup and reset-password.sh
// keep their existing meaning.
const (
	RoleOperator = "operator"
	RoleAdmin    = "admin"

	MinUsernameLen = 3
	MaxUsernameLen = 32
)

var (
	ErrUserInvalid      = errors.New("invalid user")
	ErrUsernameTaken    = errors.New("username already exists")
	ErrUserNotFound     = errors.New("user not found")
	ErrLastUserDisabled = errors.New("cannot disable the last enabled account")
)

// User is one portal account. PasswordHash is omitted from JSON.
type User struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	Role         string    `json:"role"`
	Disabled     bool      `json:"disabled"`
	CreatedBy    string    `json:"created_by"`
	CreatedAt    time.Time `json:"created_at"`
}

// ValidUsername reports whether name is usable: lowercase letters, digits, dot,
// dash and underscore, with a bounded length.
func ValidUsername(name string) bool {
	n := utf8.RuneCountInString(name)
	if n < MinUsernameLen || n > MaxUsernameLen {
		return false
	}
	for _, r := range name {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_'
		if !ok {
			return false
		}
	}
	return true
}

// NormalizeUsername lowercases and trims a submitted username.
func NormalizeUsername(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// ValidRole reports whether role is a known role.
func ValidRole(role string) bool { return role == RoleOperator || role == RoleAdmin }

const userCols = `id, username, password_hash, role, disabled, created_by, created_at`

// CreateUser inserts an account. role defaults to admin when empty.
func (d *DB) CreateUser(username, passwordHash, role, createdBy string) (*User, error) {
	username = NormalizeUsername(username)
	if !ValidUsername(username) {
		return nil, fmt.Errorf("%w: username must be 3-32 characters of a-z, 0-9, dot, dash or underscore", ErrUserInvalid)
	}
	if role == "" {
		role = RoleAdmin
	}
	if !ValidRole(role) {
		return nil, fmt.Errorf("%w: unknown role %q", ErrUserInvalid, role)
	}
	if passwordHash == "" {
		return nil, fmt.Errorf("%w: empty password hash", ErrUserInvalid)
	}
	var u User
	err := d.QueryRow(`
INSERT INTO users(username, password_hash, role, created_by)
VALUES ($1,$2,$3,$4)
RETURNING `+userCols, username, passwordHash, role, createdBy).
		Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Disabled, &u.CreatedBy, &u.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrUsernameTaken
		}
		return nil, err
	}
	return &u, nil
}

// ListUsers returns every account, newest first.
func (d *DB) ListUsers() ([]User, error) {
	rows, err := d.Query(`SELECT ` + userCols + ` FROM users ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Disabled, &u.CreatedBy, &u.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// UserByUsername returns the account with this username (case-insensitive).
func (d *DB) UserByUsername(username string) (*User, error) {
	var u User
	err := d.QueryRow(`SELECT `+userCols+` FROM users WHERE lower(username)=lower($1)`, NormalizeUsername(username)).
		Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Disabled, &u.CreatedBy, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// UserByID returns one account by id.
func (d *DB) UserByID(id int64) (*User, error) {
	var u User
	err := d.QueryRow(`SELECT `+userCols+` FROM users WHERE id=$1`, id).
		Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Disabled, &u.CreatedBy, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// UserAuthState is the per-request validity check for a token: the current
// token version and whether the account is still usable.
func (d *DB) UserAuthState(id int64) (version int64, disabled bool, role string, err error) {
	err = d.QueryRow(`SELECT token_version, disabled, role FROM users WHERE id=$1`, id).
		Scan(&version, &disabled, &role)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, true, "", ErrUserNotFound
	}
	return version, disabled, role, err
}

// SetUserPassword stores a new hash and invalidates every issued token.
func (d *DB) SetUserPassword(id int64, passwordHash string) error {
	res, err := d.Exec(`UPDATE users SET password_hash=$2, token_version=token_version+1 WHERE id=$1`, id, passwordHash)
	if err != nil {
		return err
	}
	return expectOneRow(res, ErrUserNotFound)
}

// SetUserDisabled toggles the account and invalidates its tokens. There is no
// last-account guard: the operator credential lives in settings and stays usable
// even when every portal account is disabled.
func (d *DB) SetUserDisabled(id int64, disabled bool) error {
	res, err := d.Exec(`UPDATE users SET disabled=$2, token_version=token_version+1 WHERE id=$1`, id, disabled)
	if err != nil {
		return err
	}
	return expectOneRow(res, ErrUserNotFound)
}

// DeleteUser removes the account.
func (d *DB) DeleteUser(id int64) error {
	res, err := d.Exec(`DELETE FROM users WHERE id=$1`, id)
	if err != nil {
		return err
	}
	return expectOneRow(res, ErrUserNotFound)
}

func expectOneRow(res sql.Result, notFound error) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return notFound
	}
	return nil
}
