package admin_test

import (
	"os"
	"testing"

	"github.com/duxweb/aula/aulatest"
)

func TestModulePages(t *testing.T) {
	aulatest.CheckModule(t, "..", os.DirFS(".."), []string{"en-US", "zh-CN"}, aulatest.Options{Module: "install"})
}
