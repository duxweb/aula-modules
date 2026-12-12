package service

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

type RoleDataScope struct {
	Resource string         `json:"resource"`
	Read     aula.DataScope `json:"read"`
	Write    aula.DataScope `json:"write"`
}

func DecodeRoleDataScopes(raw []byte) ([]RoleDataScope, error) {
	var rules []RoleDataScope
	if err := json.Unmarshal(raw, &rules); err != nil || rules == nil {
		return nil, errors.New("Data scopes must be an array of resource rules")
	}
	seen := make(map[string]bool, len(rules))
	for _, rule := range rules {
		if rule.Resource == "" || !rule.Read.Valid() || !rule.Write.Valid() {
			return nil, errors.New("Each data scope requires a resource and valid read and write scopes")
		}
		if seen[rule.Resource] {
			return nil, errors.New("Each resource may appear only once in data scopes")
		}
		seen[rule.Resource] = true
	}
	return rules, nil
}

func (svc *Service) ResolveDataScope(ctx context.Context, resource string) (aula.DataScopeGrant, error) {
	grant := aula.DataScopeGrant{Read: aula.ScopeNone, Write: aula.ScopeNone}
	info := auth.InfoFromContext(ctx)
	if info == nil {
		return grant, nil
	}
	id := core.Cast[uint64](info.Data["id"])
	if id == 0 {
		return grant, nil
	}
	admin, err := svc.loadAdmin(ctx, id)
	if err != nil || admin == nil || !admin.Enabled {
		return grant, err
	}
	grant.ActorID = admin.ID
	read, write := aula.ScopeAll, aula.ScopeAll
	if !admin.Superuser {
		if admin.RoleID == 0 {
			return grant, nil
		}
		role, err := svc.loadRole(ctx, admin.RoleID)
		if err != nil || role == nil {
			return grant, err
		}
		if role.scopeErr != nil {
			return grant, role.scopeErr
		}
		if len(role.scopes) == 0 {
			return grant, nil
		}
		rule, ok := role.scopes[resource]
		if !ok {
			return grant, nil
		}
		read, write = rule.Read, rule.Write
	}
	if read == aula.ScopeNone && write == aula.ScopeNone {
		return grant, nil
	}
	tree := read == aula.ScopeDepartmentTree || write == aula.ScopeDepartmentTree
	departments, err := svc.scopeDepartments(ctx, admin.DepartmentID, tree)
	if err != nil {
		return grant, err
	}
	if len(departments) != 0 {
		grant.DepartmentID = admin.DepartmentID
		if tree {
			grant.DepartmentIDs = departments
		}
	} else {
		if read == aula.ScopeDepartment || read == aula.ScopeDepartmentTree {
			read = aula.ScopeNone
		}
		if write == aula.ScopeDepartment || write == aula.ScopeDepartmentTree {
			write = aula.ScopeNone
		}
	}
	grant.Read, grant.Write = read, write
	return grant, nil
}

func (svc *Service) scopeDepartments(ctx context.Context, departmentID uint64, tree bool) ([]uint64, error) {
	if departmentID == 0 {
		return nil, nil
	}
	if !tree && svc.readCache(ctx) == nil {
		exists, err := svc.DB.Use[model.Department]().UsePrimary().Where("ID", departmentID).Exists(ctx)
		if err != nil || !exists {
			return nil, err
		}
		return []uint64{departmentID}, nil
	}
	parents, children, err := svc.loadDepartmentTree(ctx)
	if err != nil {
		return nil, err
	}
	if !tree {
		if _, exists := parents[departmentID]; !exists {
			return nil, nil
		}
		return []uint64{departmentID}, nil
	}
	return resolveSubtreeFromMaps(departmentID, parents, children), nil
}
