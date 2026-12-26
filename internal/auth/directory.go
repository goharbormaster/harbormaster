package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/storage"
	"golang.org/x/crypto/bcrypt"
)

// Managed directory: first-class users and groups stored in the shared
// storage backend (see storage.UserStore/GroupStore), administered via
// the users:read/users:write permissions (any role may be granted them;
// admin holds them through "*"). Managed users sign in with their own
// username/email + password and receive roles from their group
// memberships: each group's stored roles, plus any roles the group NAME
// maps to via the settings/env group->role mapping. Their personal API
// tokens link back to the user record (APIToken.UserID) and are
// re-resolved from it at authentication time, so disabling a user kills
// their tokens immediately. The env-configured local user remains a
// separate bootstrap principal and is never listed here.

var (
	// ErrValidation marks user/group input validation failures (HTTP 400).
	ErrValidation = errors.New("validation failed")
	// ErrUserConflict marks uniqueness collisions (HTTP 409).
	ErrUserConflict = errors.New("user already exists")
	// ErrGroupConflict marks group-name collisions (HTTP 409).
	ErrGroupConflict = errors.New("group already exists")
	// ErrManagedUserDisabled: login/token use for a disabled managed user (HTTP 403 at login).
	ErrManagedUserDisabled = errors.New("managed user account is disabled")
	// ErrManagedCredentials: a managed user matched the identifier but the password did not.
	ErrManagedCredentials = errors.New("invalid managed user credentials")
)

const managedMinPasswordLen = 12

// bcryptCost for new password hashes (existing hashes still verify).
const bcryptCost = 12

// commonPasswords is a small blocklist screened (case-insensitively)
// alongside the length floor — the most-guessed values must not be
// accepted for a privileged control-plane account.
var commonPasswords = map[string]bool{
	"password": true, "password1": true, "password123": true,
	"123456": true, "12345678": true, "123456789": true, "1234567890": true,
	"qwerty": true, "qwerty123": true, "letmein": true, "admin": true,
	"administrator": true, "harbormaster": true, "kubernetes": true,
	"changeme": true, "default": true, "root": true, "toor": true,
}

func isCommonPassword(pw string) bool {
	lower := strings.ToLower(pw)
	if commonPasswords[lower] {
		return true
	}
	for marker := range map[string]bool{"123456": true, "qwerty": true} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

var managedNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// UserInput is the create/update payload for a managed user. On update,
// an empty Password keeps the existing password.
type UserInput struct {
	Username    string
	Email       string
	Password    string
	DisplayName string
	FirstName   string
	LastName    string
	Title       string
	Bio         string
	Disabled    bool
	Groups      []string
}

// ProfileInput is the self-service profile update for a managed user
// (display fields + email; username, password, groups and the disabled
// flag stay administrator-controlled).
type ProfileInput struct {
	Email       string
	DisplayName string
	FirstName   string
	LastName    string
	Title       string
	Bio         string
	// ShowConsole nil = leave unchanged.
	ShowConsole *bool
}

// GroupInput is the create/update payload for a managed group. On
// update the name is immutable (path ID wins). Permissions are direct
// per-permission grants (e.g. "clusters:read", or "*" for full access);
// Roles remain accepted for backward compatibility.
type GroupInput struct {
	Name        string
	Description string
	Roles       []string
	Permissions []string
}

func validationErr(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrValidation, fmt.Sprintf(format, args...))
}

func newRandomID(prefix string) (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate %s id: %w", prefix, err)
	}
	return hex.EncodeToString(raw), nil
}

// ManagedSubject returns the canonical subject for a managed user ID.
func ManagedSubject(userID string) string {
	return "user:" + userID
}

func managedUserIDFromSubject(subject string) (string, bool) {
	id, ok := strings.CutPrefix(subject, "user:")
	return id, ok && id != ""
}

// recountManagedUsers refreshes the Enabled()/PasswordEnabled() gate.
func (s *Service) recountManagedUsers(ctx context.Context) {
	if s == nil || s.userStore == nil {
		return
	}
	users, err := s.userStore.List(ctx)
	if err != nil {
		slog.Debug("managed user count failed", "error", err)
		return
	}
	s.managedHasUsers.Store(len(users) > 0)
}

// sanitizeUser returns a copy safe to serve (no password hash).
func sanitizeUser(u model.UserAccount) model.UserAccount {
	u.PasswordHash = ""
	u.Groups = append([]string(nil), u.Groups...)
	if u.LastLoginAt != nil {
		t := *u.LastLoginAt
		u.LastLoginAt = &t
	}
	return u
}

func validateManagedUsername(username string) error {
	if !managedNameRe.MatchString(username) {
		return validationErr("invalid username %q: must start alphanumeric, contain only letters, digits, dots, dashes or underscores (max 64 chars)", username)
	}
	return nil
}

func validateManagedEmail(email string) error {
	if email == "" {
		return nil
	}
	if len(email) > 254 || strings.ContainsAny(email, " \t\n") || strings.Count(email, "@") != 1 {
		return validationErr("invalid email %q", email)
	}
	local, domain, _ := strings.Cut(email, "@")
	if local == "" || domain == "" {
		return validationErr("invalid email %q", email)
	}
	return nil
}

func validateManagedPassword(password string, required bool) error {
	if password == "" {
		if required {
			return validationErr("password is required (min %d characters)", managedMinPasswordLen)
		}
		return nil
	}
	if len(password) < managedMinPasswordLen {
		return validationErr("password must be at least %d characters", managedMinPasswordLen)
	}
	if isCommonPassword(password) {
		return validationErr("password is too common; choose a less guessable passphrase")
	}
	return nil
}

// dedupeTrimmed trims, drops empties and de-duplicates, preserving order.
func dedupeTrimmed(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := []string{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func (s *Service) validateGroupsExist(ctx context.Context, names []string) ([]string, error) {
	names = dedupeTrimmed(names)
	if len(names) == 0 {
		return names, nil
	}
	if s.groupStore == nil {
		return nil, validationErr("group management is not available")
	}
	for _, name := range names {
		if _, err := s.groupStore.GetByID(ctx, name); err != nil {
			if errors.Is(err, storage.ErrGroupNotFound) {
				return nil, validationErr("unknown group %q", name)
			}
			return nil, fmt.Errorf("check group %q: %w", name, err)
		}
	}
	return names, nil
}

// checkUserUniqueness enforces username/email uniqueness across managed
// users (case-insensitive) and against the env local username. excludeID
// skips the user being updated.
func (s *Service) checkUserUniqueness(ctx context.Context, username, email, excludeID string) error {
	if s.username != "" && strings.EqualFold(username, s.username) {
		return validationErr("username %q is reserved by the environment local user", username)
	}
	users, err := s.userStore.List(ctx)
	if err != nil {
		return fmt.Errorf("list users: %w", err)
	}
	for _, u := range users {
		if u.ID == excludeID {
			continue
		}
		if strings.EqualFold(u.Username, username) {
			return fmt.Errorf("%w: username %q already exists", ErrUserConflict, username)
		}
		if email != "" && strings.EqualFold(u.Email, email) {
			return fmt.Errorf("%w: email %q already exists", ErrUserConflict, email)
		}
	}
	return nil
}

// --- Users ---

// ListUsers returns all managed users (password hashes stripped).
func (s *Service) ListUsers(ctx context.Context) ([]model.UserAccount, error) {
	if s == nil || s.userStore == nil {
		return []model.UserAccount{}, nil
	}
	users, err := s.userStore.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	out := make([]model.UserAccount, 0, len(users))
	for _, u := range users {
		out = append(out, sanitizeUser(u))
	}
	return out, nil
}

// GetUser returns one managed user (password hash stripped).
func (s *Service) GetUser(ctx context.Context, id string) (model.UserAccount, error) {
	if s == nil || s.userStore == nil {
		return model.UserAccount{}, fmt.Errorf("%w: %q", storage.ErrUserNotFound, id)
	}
	u, err := s.userStore.GetByID(ctx, id)
	if err != nil {
		return model.UserAccount{}, err
	}
	return sanitizeUser(u), nil
}

// CreateUser adds a managed user with a freshly hashed password.
func (s *Service) CreateUser(ctx context.Context, in UserInput) (model.UserAccount, error) {
	if s == nil || s.userStore == nil {
		return model.UserAccount{}, validationErr("user management is not available")
	}
	in.Username = strings.TrimSpace(in.Username)
	in.Email = strings.TrimSpace(in.Email)
	if err := validateManagedUsername(in.Username); err != nil {
		return model.UserAccount{}, err
	}
	if err := validateManagedEmail(in.Email); err != nil {
		return model.UserAccount{}, err
	}
	if err := validateManagedPassword(in.Password, true); err != nil {
		return model.UserAccount{}, err
	}
	groups, err := s.validateGroupsExist(ctx, in.Groups)
	if err != nil {
		return model.UserAccount{}, err
	}
	if err := s.checkUserUniqueness(ctx, in.Username, in.Email, ""); err != nil {
		return model.UserAccount{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcryptCost)
	if err != nil {
		return model.UserAccount{}, fmt.Errorf("hash password: %w", err)
	}
	id, err := newRandomID("user")
	if err != nil {
		return model.UserAccount{}, err
	}
	now := time.Now().UTC()
	u := model.UserAccount{
		ID: id, Username: in.Username, Email: in.Email, PasswordHash: string(hash),
		DisplayName: strings.TrimSpace(in.DisplayName), FirstName: strings.TrimSpace(in.FirstName),
		LastName: strings.TrimSpace(in.LastName), Title: strings.TrimSpace(in.Title),
		Bio: strings.TrimSpace(in.Bio), Disabled: in.Disabled, Groups: groups,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.userStore.Upsert(ctx, u); err != nil {
		return model.UserAccount{}, fmt.Errorf("store user: %w", err)
	}
	s.managedHasUsers.Store(true)
	return sanitizeUser(u), nil
}

// UpdateUser replaces a managed user's editable fields. An empty
// Password keeps the current one.
func (s *Service) UpdateUser(ctx context.Context, id string, in UserInput) (model.UserAccount, error) {
	if s == nil || s.userStore == nil {
		return model.UserAccount{}, fmt.Errorf("%w: %q", storage.ErrUserNotFound, id)
	}
	existing, err := s.userStore.GetByID(ctx, id)
	if err != nil {
		return model.UserAccount{}, err
	}
	in.Username = strings.TrimSpace(in.Username)
	in.Email = strings.TrimSpace(in.Email)
	if err := validateManagedUsername(in.Username); err != nil {
		return model.UserAccount{}, err
	}
	if err := validateManagedEmail(in.Email); err != nil {
		return model.UserAccount{}, err
	}
	if err := validateManagedPassword(in.Password, false); err != nil {
		return model.UserAccount{}, err
	}
	groups, err := s.validateGroupsExist(ctx, in.Groups)
	if err != nil {
		return model.UserAccount{}, err
	}
	if err := s.checkUserUniqueness(ctx, in.Username, in.Email, id); err != nil {
		return model.UserAccount{}, err
	}
	if in.Password != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcryptCost)
		if err != nil {
			return model.UserAccount{}, fmt.Errorf("hash password: %w", err)
		}
		existing.PasswordHash = string(hash)
	}
	existing.Username = in.Username
	existing.Email = in.Email
	existing.DisplayName = strings.TrimSpace(in.DisplayName)
	existing.FirstName = strings.TrimSpace(in.FirstName)
	existing.LastName = strings.TrimSpace(in.LastName)
	existing.Title = strings.TrimSpace(in.Title)
	existing.Bio = strings.TrimSpace(in.Bio)
	existing.Disabled = in.Disabled
	existing.Groups = groups
	existing.UpdatedAt = time.Now().UTC()
	if err := s.userStore.Upsert(ctx, existing); err != nil {
		return model.UserAccount{}, fmt.Errorf("store user: %w", err)
	}
	if existing.Disabled {
		// SessionIdentity re-validates disabled users per request, so a
		// persistence failure here is not fatal: startup restore drops
		// leftovers.
		_ = s.deleteSessionsForSubject(ManagedSubject(id))
	}
	return sanitizeUser(existing), nil
}

// UpdateManagedProfile applies a managed user's self-service profile
// changes (display fields + email), preserving password, groups and
// the disabled flag.
func (s *Service) UpdateManagedProfile(ctx context.Context, userID string, in ProfileInput) (model.UserAccount, error) {
	if s == nil || s.userStore == nil {
		return model.UserAccount{}, fmt.Errorf("%w: %q", storage.ErrUserNotFound, userID)
	}
	u, err := s.userStore.GetByID(ctx, userID)
	if err != nil {
		return model.UserAccount{}, err
	}
	email := strings.TrimSpace(in.Email)
	if err := validateManagedEmail(email); err != nil {
		return model.UserAccount{}, err
	}
	if email != u.Email {
		if err := s.checkUserUniqueness(ctx, u.Username, email, userID); err != nil {
			return model.UserAccount{}, err
		}
	}
	u.Email = email
	u.DisplayName = strings.TrimSpace(in.DisplayName)
	u.FirstName = strings.TrimSpace(in.FirstName)
	u.LastName = strings.TrimSpace(in.LastName)
	u.Title = strings.TrimSpace(in.Title)
	u.Bio = strings.TrimSpace(in.Bio)
	if in.ShowConsole != nil {
		u.ShowConsole = in.ShowConsole
	}
	u.UpdatedAt = time.Now().UTC()
	if err := s.userStore.Upsert(ctx, u); err != nil {
		return model.UserAccount{}, fmt.Errorf("store user: %w", err)
	}
	return sanitizeUser(u), nil
}

// DeleteUser removes a managed user and revokes all of their personal
// API tokens. actorSubject is the caller's subject; deleting your own
// managed account is refused.
func (s *Service) DeleteUser(ctx context.Context, actorSubject, id string) error {
	if s == nil || s.userStore == nil {
		return fmt.Errorf("%w: %q", storage.ErrUserNotFound, id)
	}
	if actorSubject == ManagedSubject(id) {
		return validationErr("you cannot delete your own account")
	}
	if _, err := s.userStore.GetByID(ctx, id); err != nil {
		return err
	}
	// Revoke the user's tokens first so no credential outlives the user.
	if s.tokenStore != nil {
		tokens, err := s.tokenStore.List(ctx)
		if err != nil {
			return fmt.Errorf("list api tokens: %w", err)
		}
		s.tokenMu.Lock()
		for _, tok := range tokens {
			if tok.UserID == id && !tok.Revoked {
				tok.Revoked = true
				if err := s.tokenStore.Upsert(ctx, tok); err != nil {
					s.tokenMu.Unlock()
					return fmt.Errorf("revoke user api token: %w", err)
				}
			}
		}
		s.tokenMu.Unlock()
	}
	if err := s.userStore.Delete(ctx, id); err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	// SessionIdentity re-validates deleted users per request, so a
	// persistence failure here is not fatal: startup restore drops
	// leftovers.
	_ = s.deleteSessionsForSubject(ManagedSubject(id))
	s.recountManagedUsers(ctx)
	return nil
}

// --- Groups ---

// ListGroups returns all managed groups, name-sorted.
func (s *Service) ListGroups(ctx context.Context) ([]model.UserGroup, error) {
	if s == nil || s.groupStore == nil {
		return []model.UserGroup{}, nil
	}
	groups, err := s.groupStore.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Name < groups[j].Name })
	return groups, nil
}

// GetGroup returns one managed group by name.
func (s *Service) GetGroup(ctx context.Context, name string) (model.UserGroup, error) {
	if s == nil || s.groupStore == nil {
		return model.UserGroup{}, fmt.Errorf("%w: %q", storage.ErrGroupNotFound, name)
	}
	return s.groupStore.GetByID(ctx, name)
}

func (s *Service) validateGroupInput(in GroupInput) (GroupInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.Roles = dedupeTrimmed(in.Roles)
	if !managedNameRe.MatchString(in.Name) {
		return in, validationErr("invalid group name %q: must start alphanumeric, contain only letters, digits, dots, dashes or underscores (max 64 chars)", in.Name)
	}
	if len(in.Description) > 512 {
		return in, validationErr("group description is too long (max 512 chars)")
	}
	for _, r := range in.Roles {
		if _, ok := s.roleDefs[Role(r)]; !ok {
			return in, validationErr("unknown role %q (define it via custom roles or use admin/operator/viewer)", r)
		}
	}
	in.Permissions = dedupeTrimmed(in.Permissions)
	for _, p := range in.Permissions {
		if !knownPermission(Permission(p)) {
			return in, validationErr("unknown permission %q", p)
		}
	}
	return in, nil
}

// CreateGroup adds a managed group.
func (s *Service) CreateGroup(ctx context.Context, in GroupInput) (model.UserGroup, error) {
	if s == nil || s.groupStore == nil {
		return model.UserGroup{}, validationErr("group management is not available")
	}
	in, err := s.validateGroupInput(in)
	if err != nil {
		return model.UserGroup{}, err
	}
	if _, err := s.groupStore.GetByID(ctx, in.Name); err == nil {
		return model.UserGroup{}, fmt.Errorf("%w: group %q already exists", ErrGroupConflict, in.Name)
	} else if !errors.Is(err, storage.ErrGroupNotFound) {
		return model.UserGroup{}, fmt.Errorf("check group %q: %w", in.Name, err)
	}
	now := time.Now().UTC()
	g := model.UserGroup{
		ID: in.Name, Name: in.Name, Description: in.Description, Roles: in.Roles,
		Permissions: append([]string(nil), in.Permissions...),
		CreatedAt:   now, UpdatedAt: now,
	}
	if err := s.groupStore.Upsert(ctx, g); err != nil {
		return model.UserGroup{}, fmt.Errorf("store group: %w", err)
	}
	return g, nil
}

// builtinGroups are seeded at startup when missing (existing groups
// are never overwritten, so operator customizations survive). The
// third group's name is "user" while its role is the read-only
// "viewer" preset — groups are the managed-directory records,
// roles remain the permission bundles they reference.
var builtinGroups = []GroupInput{
	{Name: "admin", Description: "Built-in administrators (all permissions)", Roles: []string{string(RoleAdmin)}},
	{Name: "operator", Description: "Built-in operators (day-2 operations)", Roles: []string{string(RoleOperator)}},
	{Name: "user", Description: "Built-in users (read-only)", Roles: []string{string(RoleViewer)}},
	{Name: "network-admin", Description: "Built-in network administrators (address pools, DNS, domains)", Roles: []string{string(RoleNetworkAdmin)}},
	{Name: "developer", Description: "Built-in developers (app installs, cluster inspection)", Roles: []string{string(RoleDeveloper)}},
}

// IsBuiltinGroup reports whether name is one of the seeded groups,
// which are permanent (never deleted).
func IsBuiltinGroup(name string) bool {
	for _, g := range builtinGroups {
		if g.Name == name {
			return true
		}
	}
	return false
}

// EnsureBuiltinGroups creates the builtin groups (admin, operator,
// user) when they do not exist yet. Idempotent: existing groups —
// including operator-customized ones with the same names — are
// left untouched.
func (s *Service) EnsureBuiltinGroups(ctx context.Context) error {
	if s == nil || s.groupStore == nil {
		return nil
	}
	for _, in := range builtinGroups {
		if _, err := s.groupStore.GetByID(ctx, in.Name); err == nil {
			continue
		} else if !errors.Is(err, storage.ErrGroupNotFound) {
			return fmt.Errorf("check builtin group %q: %w", in.Name, err)
		}
		if _, err := s.CreateGroup(ctx, in); err != nil {
			return fmt.Errorf("seed builtin group %q: %w", in.Name, err)
		}
	}
	return nil
}

// UpdateGroup replaces a group's description/roles/permissions (name is immutable).
func (s *Service) UpdateGroup(ctx context.Context, name string, in GroupInput) (model.UserGroup, error) {
	if s == nil || s.groupStore == nil {
		return model.UserGroup{}, fmt.Errorf("%w: %q", storage.ErrGroupNotFound, name)
	}
	existing, err := s.groupStore.GetByID(ctx, name)
	if err != nil {
		return model.UserGroup{}, err
	}
	in.Name = name
	in, err = s.validateGroupInput(in)
	if err != nil {
		return model.UserGroup{}, err
	}
	existing.Description = in.Description
	existing.Roles = in.Roles
	existing.Permissions = append([]string(nil), in.Permissions...)
	existing.UpdatedAt = time.Now().UTC()
	if err := s.groupStore.Upsert(ctx, existing); err != nil {
		return model.UserGroup{}, fmt.Errorf("store group: %w", err)
	}
	return existing, nil
}

// DeleteGroup removes a group and strips it from every member's
// membership list. Builtin groups (admin/operator/user) are permanent.
func (s *Service) DeleteGroup(ctx context.Context, name string) error {
	if s == nil || s.groupStore == nil {
		return fmt.Errorf("%w: %q", storage.ErrGroupNotFound, name)
	}
	if IsBuiltinGroup(name) {
		return fmt.Errorf("%w: builtin group %q cannot be deleted", ErrValidation, name)
	}
	if _, err := s.groupStore.GetByID(ctx, name); err != nil {
		return err
	}
	if s.userStore != nil {
		users, err := s.userStore.List(ctx)
		if err != nil {
			return fmt.Errorf("list users: %w", err)
		}
		for _, u := range users {
			if !containsString(u.Groups, name) {
				continue
			}
			u.Groups = removeString(u.Groups, name)
			u.UpdatedAt = time.Now().UTC()
			if err := s.userStore.Upsert(ctx, u); err != nil {
				return fmt.Errorf("strip group %q from user %q: %w", name, u.Username, err)
			}
		}
	}
	if err := s.groupStore.Delete(ctx, name); err != nil {
		return fmt.Errorf("delete group: %w", err)
	}
	return nil
}

func containsString(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

func removeString(list []string, v string) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		if s != v {
			out = append(out, s)
		}
	}
	return out
}

// --- Authentication ---

// AuthenticateManagedUser verifies a managed user by username or email
// + password. It returns (nil, nil) when no managed user matches the
// identifier (callers fall through to other providers), a wrapped
// ErrManagedUserDisabled / ErrManagedCredentials when a user matches but
// cannot sign in, and a fresh identity on success.
func (s *Service) AuthenticateManagedUser(ctx context.Context, identifier, password string) (*Identity, error) {
	if s == nil || s.userStore == nil {
		return nil, nil
	}
	identifier = strings.TrimSpace(identifier)
	if identifier == "" {
		return nil, nil
	}
	users, err := s.userStore.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	var found *model.UserAccount
	for i := range users {
		if strings.EqualFold(users[i].Username, identifier) {
			found = &users[i]
			break
		}
	}
	if found == nil {
		for i := range users {
			if users[i].Email != "" && strings.EqualFold(users[i].Email, identifier) {
				found = &users[i]
				break
			}
		}
	}
	if found == nil {
		return nil, nil
	}
	if found.Disabled {
		return nil, fmt.Errorf("%w: %q", ErrManagedUserDisabled, found.Username)
	}
	if password == "" || bcrypt.CompareHashAndPassword([]byte(found.PasswordHash), []byte(password)) != nil {
		return nil, fmt.Errorf("%w", ErrManagedCredentials)
	}
	// Best-effort last-login stamp.
	now := time.Now().UTC()
	found.LastLoginAt = &now
	if err := s.userStore.Upsert(ctx, *found); err != nil {
		slog.Debug("failed to stamp managed user last login", "error", err)
	}
	return s.identityForManagedUser(ctx, *found)
}

// identityForManagedUser builds a fresh identity from a managed user
// record: roles come from each member group's stored roles plus the
// settings/env name mapping (default role applies only when the user
// has groups but none map to a role).
func (s *Service) identityForManagedUser(ctx context.Context, u model.UserAccount) (*Identity, error) {
	roles := []Role{}
	seen := make(map[Role]bool)
	add := func(r Role) {
		if r != "" && !seen[r] {
			seen[r] = true
			roles = append(roles, r)
		}
	}
	directPerms := make(map[Permission]bool)
	if s.groupStore != nil && len(u.Groups) > 0 {
		groups, err := s.groupStore.List(ctx)
		if err != nil {
			return nil, fmt.Errorf("list groups: %w", err)
		}
		byName := make(map[string]model.UserGroup, len(groups))
		for _, g := range groups {
			byName[g.Name] = g
		}
		for _, name := range u.Groups {
			if g, ok := byName[name]; ok {
				for _, r := range g.Roles {
					add(Role(r))
				}
				for _, p := range g.Permissions {
					directPerms[Permission(p)] = true
				}
			}
		}
	}
	if len(u.Groups) > 0 && len(roles) == 0 && len(directPerms) == 0 && strings.TrimSpace(s.defaultGroup) != "" {
		fallbackRoles, fallbackDirect := s.groupGrants(ctx, []string{s.defaultGroup})
		for _, r := range fallbackRoles {
			add(r)
		}
		for _, p := range fallbackDirect {
			directPerms[p] = true
		}
	}
	direct := make([]Permission, 0, len(directPerms))
	for p := range directPerms {
		direct = append(direct, p)
	}
	sort.Slice(direct, func(i, j int) bool { return direct[i] < direct[j] })
	return &Identity{
		Subject:     ManagedSubject(u.ID),
		Username:    u.Username,
		Email:       u.Email,
		DisplayName: u.DisplayName,
		FirstName:   u.FirstName,
		LastName:    u.LastName,
		Title:       u.Title,
		Bio:         u.Bio,
		ShowConsole: u.ShowConsole,
		Provider:    "managed",
		Groups:      append([]string(nil), u.Groups...),
		Roles:       roles,
		Permissions: s.permissionsWithDirect(roles, direct),
		groupPerms:  direct,
	}, nil
}

// permissionsWithDirect unions role-derived permissions with direct
// group grants ("*" expands like the admin wildcard).
func (s *Service) permissionsWithDirect(roles []Role, direct []Permission) []Permission {
	perms := s.effectivePermissions(roles)
	permSet := make(map[Permission]bool, len(perms)+len(direct))
	for _, p := range perms {
		permSet[p] = true
	}
	for _, p := range direct {
		if p == PermWildcard {
			for _, ap := range AllPermissions {
				permSet[ap] = true
			}
			for _, defPerms := range s.roleDefs {
				for _, dp := range defPerms {
					if dp != PermWildcard {
						permSet[dp] = true
					}
				}
			}
			continue
		}
		permSet[p] = true
	}
	out := make([]Permission, 0, len(permSet))
	for p := range permSet {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// identityForManagedToken resolves a token's linked managed user to a
// fresh identity. Missing/disabled users yield ok=false.
func (s *Service) identityForManagedToken(ctx context.Context, userID string) (*Identity, bool) {
	if s == nil || s.userStore == nil {
		return nil, false
	}
	u, err := s.userStore.GetByID(ctx, userID)
	if err != nil {
		if !errors.Is(err, storage.ErrUserNotFound) {
			slog.Warn("managed token user lookup failed", "error", err)
		}
		return nil, false
	}
	if u.Disabled {
		return nil, false
	}
	identity, err := s.identityForManagedUser(ctx, u)
	if err != nil {
		slog.Warn("managed token identity resolution failed", "error", err)
		return nil, false
	}
	return identity, true
}

// --- Admin token management for managed users ---

// ListTokensForUser returns token metadata for one managed user.
func (s *Service) ListTokensForUser(ctx context.Context, userID string) ([]TokenMeta, error) {
	if s == nil || s.tokenStore == nil {
		return []TokenMeta{}, nil
	}
	all, err := s.tokenStore.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list api tokens: %w", err)
	}
	out := []TokenMeta{}
	for _, t := range all {
		if t.UserID == userID {
			out = append(out, tokenMeta(t))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// RevokeTokenForUser revokes one token belonging to the given managed
// user. False (no error) when not found / not owned / already revoked.
func (s *Service) RevokeTokenForUser(ctx context.Context, userID, tokenID string) (bool, error) {
	if s == nil || s.tokenStore == nil {
		return false, nil
	}
	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()
	tok, err := s.tokenStore.GetByID(ctx, tokenID)
	if err != nil {
		if errors.Is(err, storage.ErrTokenNotFound) {
			return false, nil
		}
		return false, fmt.Errorf("get api token: %w", err)
	}
	if tok.UserID != userID || tok.Revoked {
		return false, nil
	}
	tok.Revoked = true
	if err := s.tokenStore.Upsert(ctx, tok); err != nil {
		return false, fmt.Errorf("revoke api token: %w", err)
	}
	return true, nil
}
