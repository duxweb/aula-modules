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
	defaultAuthCacheTTL           = 30 * time.Second
	defaultAuthCacheMaxSessions   = 10_000
	defaultAuthCacheMaxEntries    = 10_000
	defaultAuthCacheMaxPartitions = 256
)

type authSessionKey struct {
	partition string
	tokenHash string
}

type authIDKey struct {
	partition string
	id        uint64
}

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
	maxEntries     int
	maxPartitions  int
	sessions       map[authSessionKey]cachedSession
	sessionsGen    uint64
	admins         map[authIDKey]cachedAdmin
	adminsGen      uint64
	roles          map[authIDKey]cachedRole
	rolesGen       uint64
	departments    map[string]cachedDeptTree
	departmentsGen uint64
}

func newAuthCache(ttl time.Duration) *authCache {
	if ttl <= 0 {
		ttl = defaultAuthCacheTTL
	}
	return &authCache{
		ttl:           ttl,
		maxSessions:   defaultAuthCacheMaxSessions,
		maxEntries:    defaultAuthCacheMaxEntries,
		maxPartitions: defaultAuthCacheMaxPartitions,
		sessions:      make(map[authSessionKey]cachedSession),
		admins:        make(map[authIDKey]cachedAdmin),
		roles:         make(map[authIDKey]cachedRole),
		departments:   make(map[string]cachedDeptTree),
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
		key      authSessionKey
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

func evictOldest[K comparable, V any](m map[K]V, limit int, now time.Time, ttl time.Duration, cachedAt func(V) time.Time) {
	if limit <= 0 || len(m) < limit {
		return
	}
	for k, entry := range m {
		if now.Sub(cachedAt(entry)) >= ttl {
			delete(m, k)
		}
	}
	if len(m) < limit {
		return
	}
	type candidate struct {
		key      K
		cachedAt time.Time
	}
	all := make([]candidate, 0, len(m))
	for k, entry := range m {
		all = append(all, candidate{key: k, cachedAt: cachedAt(entry)})
	}
	slices.SortFunc(all, func(a, b candidate) int {
		return a.cachedAt.Compare(b.cachedAt)
	})
	drop := max(1, len(m)-limit+1, limit/10)
	if drop > len(all) {
		drop = len(all)
	}
	for i := 0; i < drop; i++ {
		delete(m, all[i].key)
	}
}

func (svc *Service) partitionKey(ctx context.Context) string {
	if svc == nil || svc.partition == nil {
		return ""
	}
	return svc.partition(ctx)
}

func (svc *Service) getCache() *authCache {
	if svc == nil || svc.DisableCache {
		return nil
	}
	svc.cacheOnce.Do(func() {
		svc.cache = newAuthCache(defaultAuthCacheTTL)
		if svc.DB != nil {
			handler := func(ctx context.Context, event *oro.Event) error {
				if event == nil {
					return nil
				}
				// Freeze partition and identifier before the model can change or commit completes.
				part := svc.partitionKey(ctx)
				var invalidate func()
				switch event.Table {
				case "system_administrators":
					var id uint64
					if a, _ := event.Model.(*model.Administrator); a != nil {
						id = a.ID
					}
					invalidate = func() { svc.InvalidateAdminPartition(part, id) }
				case "system_roles":
					var id uint64
					if role, _ := event.Model.(*model.Role); role != nil {
						id = role.ID
					}
					invalidate = func() { svc.InvalidateRolePartition(part, id) }
				case "system_departments":
					invalidate = func() { svc.InvalidateDepartmentsPartition(part) }
				case "system_sessions":
					var hash string
					if session, _ := event.Model.(*model.Session); session != nil {
						hash = session.TokenHash
					}
					invalidate = func() { svc.InvalidateSessionPartition(part, hash) }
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

// InvalidateAdmin evicts an administrator across all partitions (or all administrators when id == 0).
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
	for k := range c.admins {
		if k.id == id {
			delete(c.admins, k)
		}
	}
}

// InvalidateAdminPartition evicts an administrator within a single partition (or the whole partition when id == 0).
func (svc *Service) InvalidateAdminPartition(partition string, id uint64) {
	c := svc.getCache()
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.adminsGen++
	if id == 0 {
		for k := range c.admins {
			if k.partition == partition {
				delete(c.admins, k)
			}
		}
		return
	}
	delete(c.admins, authIDKey{partition: partition, id: id})
}

// InvalidateAdminContext evicts an administrator within ctx's partition.
func (svc *Service) InvalidateAdminContext(ctx context.Context, id uint64) {
	svc.InvalidateAdminPartition(svc.partitionKey(ctx), id)
}

// InvalidateRole evicts a role across all partitions (or all roles when id == 0).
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
	for k := range c.roles {
		if k.id == id {
			delete(c.roles, k)
		}
	}
}

// InvalidateRolePartition evicts a role within a single partition (or the whole partition when id == 0).
func (svc *Service) InvalidateRolePartition(partition string, id uint64) {
	c := svc.getCache()
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rolesGen++
	if id == 0 {
		for k := range c.roles {
			if k.partition == partition {
				delete(c.roles, k)
			}
		}
		return
	}
	delete(c.roles, authIDKey{partition: partition, id: id})
}

// InvalidateRoleContext evicts a role within ctx's partition.
func (svc *Service) InvalidateRoleContext(ctx context.Context, id uint64) {
	svc.InvalidateRolePartition(svc.partitionKey(ctx), id)
}

// InvalidateDepartments evicts the cached department hierarchy tree across all partitions.
func (svc *Service) InvalidateDepartments() {
	c := svc.getCache()
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.departmentsGen++
	clear(c.departments)
}

// InvalidateDepartmentsPartition evicts the cached department hierarchy tree for a single partition.
func (svc *Service) InvalidateDepartmentsPartition(partition string) {
	c := svc.getCache()
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.departmentsGen++
	delete(c.departments, partition)
}

// InvalidateDepartmentsContext evicts the cached department hierarchy tree for ctx's partition.
func (svc *Service) InvalidateDepartmentsContext(ctx context.Context) {
	svc.InvalidateDepartmentsPartition(svc.partitionKey(ctx))
}

// InvalidateSession evicts a session by token hash across all partitions (or all sessions when empty).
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
	for k := range c.sessions {
		if k.tokenHash == tokenHash {
			delete(c.sessions, k)
		}
	}
}

// InvalidateSessionPartition evicts a session within a single partition (or the whole partition when empty).
func (svc *Service) InvalidateSessionPartition(partition, tokenHash string) {
	c := svc.getCache()
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sessionsGen++
	if tokenHash == "" {
		for k := range c.sessions {
			if k.partition == partition {
				delete(c.sessions, k)
			}
		}
		return
	}
	delete(c.sessions, authSessionKey{partition: partition, tokenHash: tokenHash})
}

// InvalidateSessionContext evicts a session within ctx's partition.
func (svc *Service) InvalidateSessionContext(ctx context.Context, tokenHash string) {
	svc.InvalidateSessionPartition(svc.partitionKey(ctx), tokenHash)
}

// InvalidateAdminSessions evicts all cached sessions belonging to adminID across all partitions.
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
	for k, entry := range c.sessions {
		if entry.session.AdminID == adminID {
			delete(c.sessions, k)
		}
	}
}

// InvalidateAdminSessionsPartition evicts cached sessions for adminID within a single partition
// (or all sessions in that partition when adminID == 0).
func (svc *Service) InvalidateAdminSessionsPartition(partition string, adminID uint64) {
	c := svc.getCache()
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sessionsGen++
	for k, entry := range c.sessions {
		if k.partition == partition && (adminID == 0 || entry.session.AdminID == adminID) {
			delete(c.sessions, k)
		}
	}
}

// InvalidateAdminSessionsContext evicts cached sessions for adminID within ctx's partition.
func (svc *Service) InvalidateAdminSessionsContext(ctx context.Context, adminID uint64) {
	svc.InvalidateAdminSessionsPartition(svc.partitionKey(ctx), adminID)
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
	clear(c.departments)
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
	part := svc.partitionKey(ctx)
	key := authSessionKey{partition: part, tokenHash: tokenHash}
	var startGen uint64
	if c != nil {
		c.mu.RLock()
		entry, ok := c.sessions[key]
		ttl := c.ttl
		startGen = c.sessionsGen
		c.mu.RUnlock()
		if ok && now.Sub(entry.cachedAt) < ttl {
			if entry.session.Expires <= now.Unix() {
				svc.InvalidateSessionPartition(part, tokenHash)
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
			if _, exists := c.sessions[key]; !exists {
				c.evictSessionsLocked(now)
			}
			c.sessions[key] = cachedSession{session: *session, cachedAt: now}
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
	key := authIDKey{partition: svc.partitionKey(ctx), id: id}
	var startGen uint64
	if c != nil {
		c.mu.RLock()
		entry, ok := c.admins[key]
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
			if _, exists := c.admins[key]; !exists {
				evictOldest(c.admins, c.maxEntries, now, c.ttl, func(v cachedAdmin) time.Time { return v.cachedAt })
			}
			c.admins[key] = cachedAdmin{admin: snapshot, cachedAt: now}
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
	key := authIDKey{partition: svc.partitionKey(ctx), id: roleID}
	var startGen uint64
	if c != nil {
		c.mu.RLock()
		entry, ok := c.roles[key]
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
			if _, exists := c.roles[key]; !exists {
				evictOldest(c.roles, c.maxEntries, now, c.ttl, func(v cachedRole) time.Time { return v.cachedAt })
			}
			c.roles[key] = entry
		}
		c.mu.Unlock()
	}
	return &entry, nil
}

func (svc *Service) loadDepartmentTree(ctx context.Context) (map[uint64]uint64, map[uint64][]uint64, error) {
	now := time.Now()
	c := svc.readCache(ctx)
	part := svc.partitionKey(ctx)
	var startGen uint64
	if c != nil {
		c.mu.RLock()
		tree, ok := c.departments[part]
		ttl := c.ttl
		startGen = c.departmentsGen
		c.mu.RUnlock()
		if ok && tree.loaded && now.Sub(tree.cachedAt) < ttl {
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
			if _, exists := c.departments[part]; !exists {
				evictOldest(c.departments, c.maxPartitions, now, c.ttl, func(v cachedDeptTree) time.Time { return v.cachedAt })
			}
			c.departments[part] = cachedDeptTree{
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
