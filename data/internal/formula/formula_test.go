package formula

import (
	"strings"
	"testing"
)

func TestFunctionsAndOperators(t *testing.T) {
	cases := []struct {
		expr string
		want any
	}{
		{"round(safe_div(45, 80)*100, 1)", 56.3}, {"safe_div(5,0,9)", float64(9)}, {"5/0 + 4%0", float64(0)},
		{"abs(-2) + floor(1.8) + ceil(3.3)", float64(7)}, {"max(1,2,3) - min(5,4)", float64(-1)},
		{"if(!false && (3>=2 || false), coalesce(null, concat(upper('hi'),lower(\"THERE\"))), 'x')", "HIthere"},
		{"len('中文')", 2}, {"false && lower(2)", false}, {"true || lower(2)", true}, {"'a' < 'b' && 3!=4", true}, {"null==null", true},
	}
	for _, c := range cases {
		t.Run(c.expr, func(t *testing.T) {
			p, err := Compile([]Spec{{"x", c.expr}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			env := map[string]any{}
			if err = p.Eval(env); err != nil || env["x"] != c.want {
				t.Fatalf("got %v, %v", env["x"], err)
			}
		})
	}
}

func TestValidationAndDependencies(t *testing.T) {
	for _, expr := range []string{"bogus", "a.Method()", "sum(1)", "1;2", "safe_div(1)", strings.Repeat("(", 17) + "1" + strings.Repeat(")", 17), "1e999", "1//3", "42 +"} {
		if err := Validate(expr, nil); err == nil {
			t.Errorf("accepted %q", expr)
		}
	}
	if _, err := Compile([]Spec{{"x", "y+1"}, {"y", "x"}}, nil); err == nil {
		t.Fatal("cycle accepted")
	}
	p, err := Compile([]Spec{{"b", "a+1"}, {"a", "value*3"}}, []string{"value"})
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]any{"value": 2}
	if err = p.Eval(env); err != nil || env["b"] != float64(7) {
		t.Fatal(env, err)
	}
}
