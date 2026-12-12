package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
)

const (
	defaultAuthCacheTTL         = 30 * time.Second
	defaultAuthCacheMaxSessions = 10_000
)

type cachedSession struct {
	session  model.Session
	cachedAt time.Time
}

type cachedAdmin struct {
	admin    model.Administrator
	cachedAt time.Time
}

type cachedRole struct {
	permissions []string
	permErr     error
	scopes      map[string]RoleDataScope
	scopeErr    error
	cachedAt    time.Time
}

type cachedDeptTree struct {
	loaded   bool
	cachedAt time.Time
	parents  map[uint64]uint64
	children map[uint64][]uint64
}

type authCache struct {
	mu             sync.RWMutex
	ttl            time.Duration
	maxSessions    int
	sessions       map[string]cachedSession
	sessionsGen    uint64
	admins         map[uint64]cachedAdmin
	adminsGen      uint64
	roles          map[uint64]cachedRole
	rolesGen       uint64
	departments    cachedDeptTree
	departmentsGen uint64
}

func newAuthCache(ttl time.Duration) *authCache {
	if ttl <= 0 {
		ttl = defaultAuthCacheTTL
	}
	return &authCache{
		ttl:         ttl,
		maxSessions: defaultAuthCacheMaxSessions,
		sessions:    make(map[string]cachedSession),
		admins:      make(map[uint64]cachedAdmin),
		roles:       make(map[uint64]cachedRole),
	}
}

func (c *authCache) evictSessionsLocked(now time.Time) {
	limit := c.maxSessions
	if limit <= 0 {
		limit = defaultAuthCacheMaxSessions
	}
	if len(c.sessions) < limit {
		return
	}
	nowUnix := now.Unix()
	for k, entry := range c.sessions {
		if now.Sub(entry.cachedAt) >= c.ttl || entry.session.Expires <= nowUnix {
			delete(c.sessions, k)
		}
	}
	if len(c.sessions) < limit {
		return
	}
	type candidate struct {
		key      string
		cachedAt time.Time
	}
	all := make([]candidate, 0, len(c.sessions))
	for k, entry := range c.sessions {
		all = append(all, candidate{key: k, cachedAt: entry.cachedAt})
	}
	slices.SortFunc(all, func(a, b candidate) int {
		return a.cachedAt.Compare(b.cachedAt)
	})
	drop := max(1, len(c.sessions)-limit+1, limit/10)
	if drop > len(all) {
		drop = len(all)
	}
	for i := 0; i < drop; i++ {
		delete(c.sessions, all[i].key)
	}
}

func (svc *Service) getCache() *authCache {
	if svc == nil || svc.DisableCache {
		return nil
	}
	svc.cacheOnce.Do(func() {
		svc.cache = newAuthCache(defaultAuthCacheTTL)
		if svc.DB != nil {
			handler := func(_ context.Context, event *oro.Event) error {
				if event == nil {
					return nil
				}
				// Freeze the identifier before the model can be changed by the caller.
				var invalidate func()
				switch event.Table {
				case "system_administrators":
					var id uint64
					if a, _ := event.Model.(*model.Administrator); a != nil {
						id = a.ID
					}
					invalidate = func() { svc.InvalidateAdmin(id) }
				case "system_roles":
					var id uint64
					if role, _ := event.Model.(*model.Role); role != nil {
						id = role.ID
					}
					invalidate = func() { svc.InvalidateRole(id) }
				case "system_departments":
					invalidate = svc.InvalidateDepartments
				case "system_sessions":
					var hash string
					if session, _ := event.Model.(*model.Session); session != nil {
						hash = session.TokenHash
					}
					invalidate = func() { svc.InvalidateSession(hash) }
				default:
					return nil
				}
				// A reader can refill the old state until the outer commit.
				if err := event.DB.OnCommit(invalidate); !errors.Is(err, oro.ErrTransactionRequired) {
					return err
				}
				invalidate()
				return nil
			}
			svc.DB.On(oro.AfterCreate, handler)
			svc.DB.On(oro.AfterUpdate, handler)
			svc.DB.On(oro.AfterDelete, handler)
			svc.DB.On(oro.AfterRestore, handler)
		}
	})
	return svc.cache
}

// InvalidateAdmin evicts a single administrator (or all administrators when id == 0).
func (svc *Service) InvalidateAdmin(id uint64) {
	c := svc.getCache()
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.adminsGen++
	if id == 0 {
		clear(c.admins)
		return
	}
	delete(c.admins, id)
}

// InvalidateRole evicts a single role (or all roles when id == 0).
func (svc *Service) InvalidateRole(id uint64) {
	c := svc.getCache()
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rolesGen++
	if id == 0 {
		clear(c.roles)
		return
	}
	delete(c.roles, id)
}

// InvalidateDepartments evicts the cached department hierarchy tree.
func (svc *Service) InvalidateDepartments() {
	c := svc.getCache()
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.departmentsGen++
	c.departments = cachedDeptTree{}
}

// InvalidateSession evicts a single session by token hash (or all sessions when empty).
func (svc *Service) InvalidateSession(tokenHash string) {
	c := svc.getCache()
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sessionsGen++
	if tokenHash == "" {
		clear(c.sessions)
		return
	}
	delete(c.sessions, tokenHash)
}

// InvalidateAdminSessions evicts all cached sessions belonging to adminID.
func (svc *Service) InvalidateAdminSessions(adminID uint64) {
	c := svc.getCache()
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sessionsGen++
	if adminID == 0 {
		clear(c.sessions)
		return
	}
	for hash, entry := range c.sessions {
		if entry.session.AdminID == adminID {
			delete(c.sessions, hash)
		}
	}
}

// InvalidateAuthCache clears all cached RBAC, session, and department entries.
func (svc *Service) InvalidateAuthCache() {
	c := svc.getCache()
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sessionsGen++
	c.adminsGen++
	c.rolesGen++
	c.departmentsGen++
	clear(c.sessions)
	clear(c.admins)
	clear(c.roles)
	c.departments = cachedDeptTree{}
}

func (svc *Service) readCache(ctx context.Context) *authCache {
	if svc.DisableCache || oro.TxFromContext(ctx, svc.DB) != nil {
		return nil
	}
	return svc.getCache()
}

func (svc *Service) loadSession(ctx context.Context, tokenHash string) (*model.Session, error) {
	now := time.Now()
	c := svc.readCache(ctx)
	var startGen uint64
	if c != nil {
		c.mu.RLock()
		entry, ok := c.sessions[tokenHash]
		ttl := c.ttl
		startGen = c.sessionsGen
		c.mu.RUnlock()
		if ok && now.Sub(entry.cachedAt) < ttl {
			if entry.session.Expires <= now.Unix() {
				svc.InvalidateSession(tokenHash)
				return nil, nil
			}
			s := entry.session
			return &s, nil
		}
	}

	session, err := svc.DB.Use[model.Session]().UsePrimary().Where("TokenHash", tokenHash).First(ctx)
	if err != nil || session == nil {
		return session, err
	}
	if session.Expires > now.Unix() && c != nil {
		c.mu.Lock()
		if c.sessionsGen == startGen {
			if _, exists := c.sessions[tokenHash]; !exists {
				c.evictSessionsLocked(now)
			}
			c.sessions[tokenHash] = cachedSession{session: *session, cachedAt: now}
		}
		c.mu.Unlock()
	}
	return session, nil
}

func (svc *Service) loadAdmin(ctx context.Context, id uint64) (*model.Administrator, error) {
	if id == 0 {
		return nil, nil
	}
	now := time.Now()
	c := svc.readCache(ctx)
	var startGen uint64
	if c != nil {
		c.mu.RLock()
		entry, ok := c.admins[id]
		ttl := c.ttl
		startGen = c.adminsGen
		c.mu.RUnlock()
		if ok && now.Sub(entry.cachedAt) < ttl {
			a := entry.admin
			return &a, nil
		}
	}

	admin, err := svc.DB.Use[model.Administrator]().UsePrimary().Where("ID", id).First(ctx)
	if err != nil || admin == nil {
		return admin, err
	}
	if c != nil {
		snapshot := *admin
		snapshot.PasswordHash = ""
		c.mu.Lock()
		if c.adminsGen == startGen {
			c.admins[id] = cachedAdmin{admin: snapshot, cachedAt: now}
		}
		c.mu.Unlock()
	}
	return admin, nil
}

func (svc *Service) loadRole(ctx context.Context, roleID uint64) (*cachedRole, error) {
	if roleID == 0 {
		return nil, nil
	}
	now := time.Now()
	c := svc.readCache(ctx)
	var startGen uint64
	if c != nil {
		c.mu.RLock()
		entry, ok := c.roles[roleID]
		ttl := c.ttl
		startGen = c.rolesGen
		c.mu.RUnlock()
		if ok && now.Sub(entry.cachedAt) < ttl {
			return &entry, nil
		}
	}

	role, err := svc.DB.Use[model.Role]().UsePrimary().Where("ID", roleID).First(ctx)
	if err != nil || role == nil {
		return nil, err
	}
	var permissions []string
	var permErr error
	if role.Permissions != "" {
		if err := json.Unmarshal([]byte(role.Permissions), &permissions); err != nil {
			permErr = fmt.Errorf("role %d has invalid permissions: %w", role.ID, err)
		}
	}
	var scopes map[string]RoleDataScope
	var scopeErr error
	if rawScopes := bytes.TrimSpace(role.DataScopes); len(rawScopes) > 0 && !bytes.Equal(rawScopes, []byte("null")) {
		rules, err := DecodeRoleDataScopes(rawScopes)
		if err != nil {
			scopeErr = fmt.Errorf("role %d has invalid data scopes: %w", role.ID, err)
			slog.Warn("system: failed to decode role data scopes", "role_id", role.ID, "error", err)
		} else if len(rules) > 0 {
			scopes = make(map[string]RoleDataScope, len(rules))
			for _, rule := range rules {
				scopes[rule.Resource] = rule
			}
		}
	}
	entry := cachedRole{
		permissions: permissions,
		permErr:     permErr,
		scopes:      scopes,
		scopeErr:    scopeErr,
		cachedAt:    now,
	}
	if c != nil {
		c.mu.Lock()
		if c.rolesGen == startGen {
			c.roles[roleID] = entry
		}
		c.mu.Unlock()
	}
	return &entry, nil
}

func (svc *Service) loadDepartmentTree(ctx context.Context) (map[uint64]uint64, map[uint64][]uint64, error) {
	now := time.Now()
	c := svc.readCache(ctx)
	var startGen uint64
	if c != nil {
		c.mu.RLock()
		tree := c.departments
		ttl := c.ttl
		startGen = c.departmentsGen
		c.mu.RUnlock()
		if tree.loaded && now.Sub(tree.cachedAt) < ttl {
			return tree.parents, tree.children, nil
		}
	}

	departments, err := svc.DB.Use[model.Department]().UsePrimary().Select("ID", "ParentID").Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	parents := make(map[uint64]uint64, len(departments))
	children := make(map[uint64][]uint64)
	for _, department := range departments {
		parents[department.ID] = department.ParentID
		children[department.ParentID] = append(children[department.ParentID], department.ID)
	}
	if c != nil {
		c.mu.Lock()
		if c.departmentsGen == startGen {
			c.departments = cachedDeptTree{
				loaded:   true,
				cachedAt: now,
				parents:  parents,
				children: children,
			}
		}
		c.mu.Unlock()
	}
	return parents, children, nil
}

func resolveSubtreeFromMaps(departmentID uint64, parents map[uint64]uint64, children map[uint64][]uint64) []uint64 {
	seen := make(map[uint64]bool)
	for id := departmentID; id != 0; id = parents[id] {
		if _, exists := parents[id]; !exists || seen[id] {
			return nil
		}
		seen[id] = true
	}
	clear(seen)
	ids := []uint64{departmentID}
	seen[departmentID] = true
	for i := 0; i < len(ids); i++ {
		for _, child := range children[ids[i]] {
			if child == 0 || seen[child] {
				return nil
			}
			seen[child] = true
			ids = append(ids, child)
		}
	}
	slices.Sort(ids)
	return ids
}
