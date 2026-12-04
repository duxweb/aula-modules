package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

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
	admin, err := svc.DB.Use[model.Administrator]().UsePrimary().Select("ID", "RoleID", "DepartmentID", "Superuser").
		Where("ID", id).Where("Enabled", true).First(ctx)
	if err != nil || admin == nil {
		return grant, err
	}
	grant.ActorID = admin.ID
	read, write := aula.ScopeAll, aula.ScopeAll
	if !admin.Superuser {
		if admin.RoleID == 0 {
			return grant, nil
		}
		role, err := svc.DB.Use[model.Role]().UsePrimary().Select("DataScopes").Where("ID", admin.RoleID).First(ctx)
		if err != nil || role == nil || len(role.DataScopes) == 0 {
			return grant, err
		}
		rules, _ := DecodeRoleDataScopes(role.DataScopes)
		index := slices.IndexFunc(rules, func(rule RoleDataScope) bool { return rule.Resource == resource })
		if index < 0 {
			return grant, nil
		}
		read, write = rules[index].Read, rules[index].Write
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
	if !tree {
		department, err := svc.DB.Use[model.Department]().UsePrimary().Select("ID").Where("ID", departmentID).First(ctx)
		if err != nil || department == nil {
			return nil, err
		}
		return []uint64{departmentID}, nil
	}
	departments, err := svc.DB.Use[model.Department]().UsePrimary().Select("ID", "ParentID").Get(ctx)
	if err != nil {
		return nil, err
	}
	parents := make(map[uint64]uint64, len(departments))
	children := make(map[uint64][]uint64)
	for _, department := range departments {
		parents[department.ID] = department.ParentID
		children[department.ParentID] = append(children[department.ParentID], department.ID)
	}
	seen := make(map[uint64]bool)
	for id := departmentID; id != 0; id = parents[id] {
		if _, exists := parents[id]; !exists || seen[id] {
			return nil, nil
		}
		seen[id] = true
	}
	clear(seen)
	ids := []uint64{departmentID}
	seen[departmentID] = true
	for i := 0; i < len(ids); i++ {
		for _, child := range children[ids[i]] {
			if child == 0 || seen[child] {
				return nil, nil
			}
			seen[child] = true
			ids = append(ids, child)
		}
	}
	slices.Sort(ids)
	return ids, nil
}
