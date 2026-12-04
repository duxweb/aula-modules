package admin_test

import "testing"

func TestMenuParentsRequiresDefinitionPermission(t *testing.T) {
	f := newReportsFixture(t)
	f.call(t, "reader", "GET", "/api/admin/data/reports/menu-parents", nil, 403)
	f.call(t, "owner", "GET", "/api/admin/data/reports/menu-parents", nil, 200)
}
