// Package store is the PostgreSQL persistence layer (users / IAM).
package store

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

//go:embed schema.sql
var schemaSQL string

var (
	ErrNotFound = errors.New("introuvable")
	ErrConflict = errors.New("conflit (email ou stream id déjà utilisé)")
)

// User is a journalist / administrator account.
type User struct {
	ID           string    `json:"id"`
	Email        string    `json:"email"`
	StreamID     string    `json:"streamId"`
	StreamKey    string    `json:"streamKey"`
	Role         string    `json:"role"`
	Active       bool      `json:"active"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
	PasswordHash string    `json:"-"`
}

type CreateParams struct {
	Email    string
	Password string
	StreamID string
	Role     string
}

type UpdateParams struct {
	Email    *string
	Password *string
	Role     *string
	Active   *bool
}

type Store struct {
	pool *pgxpool.Pool
}

const cols = `id, email, password_hash, stream_id, stream_key, role, active, created_at, updated_at`

// New connects to PostgreSQL, retrying while the server is still starting.
func New(ctx context.Context, dsn string) (*Store, error) {
	var lastErr error
	for i := 0; i < 30; i++ {
		pool, err := pgxpool.New(ctx, dsn)
		if err == nil {
			if err = pool.Ping(ctx); err == nil {
				return &Store{pool: pool}, nil
			}
			pool.Close()
		}
		lastErr = err
		time.Sleep(time.Second)
	}
	return nil, fmt.Errorf("connexion PostgreSQL impossible: %w", lastErr)
}

func (s *Store) Close() { s.pool.Close() }

// Ping verifies the database connection (used by the supervision/health view).
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

func (s *Store) Migrate(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, schemaSQL)
	return err
}

// EnsureSeed creates the administrator (and an optional demo reporter) if absent.
func (s *Store) EnsureSeed(ctx context.Context, adminEmail, adminPass string, seedDemo bool) error {
	if err := s.ensureUser(ctx, adminEmail, adminPass, "admin", "admin"); err != nil {
		return fmt.Errorf("seed admin: %w", err)
	}
	if seedDemo {
		if err := s.ensureUser(ctx, "reporter@rts.ch", "reporter123", "reporter", "reporter"); err != nil {
			return fmt.Errorf("seed reporter: %w", err)
		}
	}
	return nil
}

func (s *Store) ensureUser(ctx context.Context, email, pass, streamID, role string) error {
	_, err := s.GetByEmail(ctx, email)
	if err == nil {
		return nil
	}
	if !errors.Is(err, ErrNotFound) {
		return err
	}
	_, err = s.Create(ctx, CreateParams{Email: email, Password: pass, StreamID: streamID, Role: role})
	if errors.Is(err, ErrConflict) {
		return nil
	}
	return err
}

func (s *Store) Create(ctx context.Context, p CreateParams) (*User, error) {
	email := strings.ToLower(strings.TrimSpace(p.Email))
	if email == "" || p.Password == "" {
		return nil, fmt.Errorf("email et mot de passe requis")
	}
	streamID := strings.TrimSpace(p.StreamID)
	if streamID == "" {
		streamID = deriveStreamID(email)
	}
	role := p.Role
	if role == "" {
		role = "reporter"
	}
	hash, err := HashPassword(p.Password)
	if err != nil {
		return nil, err
	}
	row := s.pool.QueryRow(ctx,
		`INSERT INTO users (email, password_hash, stream_id, stream_key, role)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING `+cols,
		email, hash, streamID, GenerateStreamKey(), role)
	return scanCreate(row)
}

func (s *Store) Update(ctx context.Context, id string, p UpdateParams) (*User, error) {
	u, err := s.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if p.Email != nil {
		u.Email = strings.ToLower(strings.TrimSpace(*p.Email))
	}
	if p.Role != nil {
		u.Role = *p.Role
	}
	if p.Active != nil {
		u.Active = *p.Active
	}
	hash := u.PasswordHash
	if p.Password != nil && *p.Password != "" {
		if hash, err = HashPassword(*p.Password); err != nil {
			return nil, err
		}
	}
	row := s.pool.QueryRow(ctx,
		`UPDATE users SET email=$1, password_hash=$2, role=$3, active=$4, updated_at=now()
		 WHERE id=$5 RETURNING `+cols,
		u.Email, hash, u.Role, u.Active, id)
	return scanCreate(row)
}

func (s *Store) Delete(ctx context.Context, id string) error {
	ct, err := s.pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, id)
	if err != nil {
		if isInvalidUUID(err) {
			return ErrNotFound
		}
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) List(ctx context.Context) ([]User, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+cols+` FROM users ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]User, 0)
	for rows.Next() {
		u, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

func (s *Store) GetByEmail(ctx context.Context, email string) (*User, error) {
	return scan(s.pool.QueryRow(ctx, `SELECT `+cols+` FROM users WHERE email=$1`,
		strings.ToLower(strings.TrimSpace(email))))
}

func (s *Store) GetByStreamID(ctx context.Context, streamID string) (*User, error) {
	return scan(s.pool.QueryRow(ctx, `SELECT `+cols+` FROM users WHERE stream_id=$1`, streamID))
}

func (s *Store) GetByID(ctx context.Context, id string) (*User, error) {
	u, err := scan(s.pool.QueryRow(ctx, `SELECT `+cols+` FROM users WHERE id=$1`, id))
	if err != nil && isInvalidUUID(err) {
		return nil, ErrNotFound
	}
	return u, err
}

// GetSetting returns the raw JSON value stored under key, or ErrNotFound.
func (s *Store) GetSetting(ctx context.Context, key string) ([]byte, error) {
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT value FROM settings WHERE key=$1`, key).Scan(&raw)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return raw, nil
}

// SetSetting upserts a raw JSON value under key.
func (s *Store) SetSetting(ctx context.Context, key string, value []byte) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO settings (key, value, updated_at) VALUES ($1, $2, now())
		 ON CONFLICT (key) DO UPDATE SET value = $2, updated_at = now()`,
		key, value)
	return err
}

// --- helpers ---------------------------------------------------------------

func scan(row pgx.Row) (*User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.StreamID, &u.StreamKey,
		&u.Role, &u.Active, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &u, nil
}

func scanCreate(row pgx.Row) (*User, error) {
	u, err := scan(row)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrConflict
		}
		return nil, err
	}
	return u, nil
}

func HashPassword(p string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	return string(b), err
}

func CheckPassword(hash, p string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(p)) == nil
}

func GenerateStreamKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func deriveStreamID(email string) string {
	local := email
	if i := strings.IndexByte(email, '@'); i > 0 {
		local = email[:i]
	}
	var sb strings.Builder
	for _, r := range strings.ToLower(local) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			sb.WriteRune(r)
		}
	}
	if sb.Len() == 0 {
		return "user"
	}
	return sb.String()
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func isInvalidUUID(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "22P02"
}
