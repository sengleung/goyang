// Copyright 2016 Google Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package yang

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openconfig/gnmi/errdiff"
)

var testdataFindModulesText = map[string]string{
	"foo":         `module foo { prefix "foo"; namespace "urn:foo"; }`,
	"bar":         `module bar { prefix "bar"; namespace "urn:bar"; }`,
	"baz":         `module baz { prefix "baz"; namespace "urn:baz"; }`,
	"dup-pre-one": `module dup-pre-one { prefix duplicate; namespace urn:duplicate:one; }`,
	"dup-pre-two": `module dup-pre-two { prefix duplicate; namespace urn:duplicate:two; }`,
	"dup-ns-one":  `module dup-ns-one { prefix ns-one; namespace urn:duplicate; }`,
	"dup-ns-two":  `module dup-ns-two { prefix ns-two; namespace urn:duplicate; }`,
}

func TestDupModule(t *testing.T) {
	tests := []struct {
		desc      string
		inModules map[string]string
		wantErr   bool
	}{{
		desc: "two modules with the same name",
		inModules: map[string]string{
			"foo": `module foo { prefix "foo"; namespace "urn:foo"; }`,
			"bar": `module foo { prefix "foo"; namespace "urn:foo"; }`,
		},
		wantErr: true,
	}}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			ms := NewModules()
			var err error
			for name, modtext := range tt.inModules {
				if err = ms.Parse(modtext, name+".yang"); err != nil {
					break
				}
			}
			if gotErr := err != nil; gotErr != tt.wantErr {
				t.Fatalf("wantErr: %v, got error: %v", tt.wantErr, err)
			}
		})
	}
}

func testModulesForTestdataModulesText(t *testing.T) *Modules {
	ms := NewModules()
	for name, modtext := range testdataFindModulesText {
		if err := ms.Parse(modtext, name+".yang"); err != nil {
			t.Fatalf("error importing testdataFindModulesText[%q]: %v", name, err)
		}
	}
	if errs := ms.Process(); errs != nil {
		for _, err := range errs {
			t.Errorf("error: %v", err)
		}
		t.Fatalf("fatal error(s) calling Process()")
	}
	return ms
}

func testModulesFindByCommonHandler(t *testing.T, i int, got, want *Module, wantError string, err error) {
	if err != nil {
		if wantError != "" {
			if !strings.Contains(err.Error(), wantError) {
				t.Errorf("[%d] want error containing %q, got %q",
					i, wantError, err.Error())
			}
		} else {
			t.Errorf("[%d] unexpected error: %v", i, err)
		}
	} else if wantError != "" {
		t.Errorf("[%d] want error containing %q, got nil", i, wantError)
	} else if want != got {
		t.Errorf("[%d] want module %#v, got %#v", i, want, got)
	}
}

func TestModulesFindByNamespace(t *testing.T) {
	ms := testModulesForTestdataModulesText(t)

	for i, tc := range []struct {
		namespace string
		want      *Module
		wantError string
	}{
		{
			namespace: "does-not-exist",
			wantError: `"does-not-exist": no such namespace`,
		},
		{
			namespace: "urn:foo",
			want:      ms.Modules["foo"],
		},
		{
			namespace: "urn:bar",
			want:      ms.Modules["bar"],
		},
		{
			namespace: "urn:baz",
			want:      ms.Modules["baz"],
		},
		{
			namespace: "urn:duplicate",
			wantError: "namespace urn:duplicate matches two or more modules (dup-ns-",
		},
	} {
		got, err := ms.FindModuleByNamespace(tc.namespace)
		testModulesFindByCommonHandler(t, i, got, tc.want, tc.wantError, err)
	}
}

func TestModuleLinkage(t *testing.T) {
	tests := []struct {
		desc          string
		inMods        map[string]string
		wantErrSubstr string
	}{{
		desc: "invalid import",
		inMods: map[string]string{
			"dev": `
				module dev {
					prefix d;
					namespace "urn:d";
					import sys { prefix sys; }

					revision 01-01-01 { description "the start of time"; }

					deviation /sys:sys/sys:hostname {
						deviate not-supported;
					}
				}`,
		},
		wantErrSubstr: "no such module",
	}, {
		desc: "valid include",
		inMods: map[string]string{
			"dev": `
				module dev {
					prefix d;
					namespace "urn:d";
					include sys;

					revision 01-01-01 { description "the start of time"; }
				}`,
			"sys": `
				submodule sys {
					belongs-to dev {
						prefix "d";
					}

					revision 01-01-01 { description "the start of time"; }

					container sys { leaf hostname { type string; } }
				}`,
		},
	}, {
		desc: "invalid include",
		inMods: map[string]string{
			"dev": `
				module dev {
					prefix d;
					namespace "urn:d";
					include sys;

					revision 01-01-01 { description "the start of time"; }
				}`,
			"sysdb": `
				submodule sysdb {
					belongs-to dev {
						prefix "d";
					}

					revision 01-01-01 { description "the start of time"; }

					container sys { leaf hostname { type string; } }
				}`,
		},
		wantErrSubstr: "no such submodule",
	}, {
		desc: "valid include in submodule",
		inMods: map[string]string{
			"dev": `
				module dev {
					prefix d;
					namespace "urn:d";
					include sys;

					revision 01-01-01 { description "the start of time"; }
				}`,
			"sys": `
				submodule sys {
					belongs-to dev {
						prefix "d";
					}
					include sysdb;

					revision 01-01-01 { description "the start of time"; }

					container sys { leaf hostname { type string; } }
				}`,
			"sysdb": `
				submodule sysdb {
					belongs-to dev {
						prefix "d";
					}

					revision 01-01-01 { description "the start of time"; }

					container sysdb { leaf hostname { type string; } }
				}`,
		},
	}, {
		desc: "invalid include in submodule",
		inMods: map[string]string{
			"dev": `
				module dev {
					prefix d;
					namespace "urn:d";
					include sys;

					revision 01-01-01 { description "the start of time"; }
				}`,
			"sys": `
				submodule sys {
					belongs-to dev {
						prefix "d";
					}
					include sysdb;

					revision 01-01-01 { description "the start of time"; }

					container sys { leaf hostname { type string; } }
				}`,
			"syyysdb": `
				submodule syyysdb {
					belongs-to dev {
						prefix "d";
					}

					revision 01-01-01 { description "the start of time"; }

					container sysdb { leaf hostname { type string; } }
				}`,
		},
		wantErrSubstr: "no such submodule",
	}, {
		desc: "valid import in submodule",
		inMods: map[string]string{
			"dev": `
				module dev {
					prefix d;
					namespace "urn:d";
					include sys;

					revision 01-01-01 { description "the start of time"; }
				}`,
			"sys": `
				submodule sys {
					belongs-to dev {
						prefix "d";
					}
					import sysdb {
						prefix "sd";
					}

					revision 01-01-01 { description "the start of time"; }

					container sys { leaf hostname { type string; } }
				}`,
			"sysdb": `
				module sysdb {
					prefix sd;
					namespace "urn:sd";

					revision 01-01-01 { description "the start of time"; }

					container sysdb { leaf hostname { type string; } }
				}`,
		},
	}, {
		desc: "invalid import in submodule",
		inMods: map[string]string{
			"dev": `
				module dev {
					prefix d;
					namespace "urn:d";
					include sys;

					revision 01-01-01 { description "the start of time"; }
				}`,
			"sys": `
				submodule sys {
					belongs-to dev {
						prefix "d";
					}
					import sysdb {
						prefix "sd";
					}

					revision 01-01-01 { description "the start of time"; }

					container sys { leaf hostname { type string; } }
				}`,
			"syyysdb": `
				module syyysdb {
					prefix sd;
					namespace "urn:sd";

					revision 01-01-01 { description "the start of time"; }

					container sysdb { leaf hostname { type string; } }
				}`,
		},
		wantErrSubstr: "no such module",
	}}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			ms := NewModules()

			for n, m := range tt.inMods {
				if err := ms.Parse(m, n); err != nil {
					t.Fatalf("cannot parse module %s, err: %v", n, err)
				}
			}

			errs := ms.Process()
			var err error
			switch len(errs) {
			case 1:
				err = errs[0]
				fallthrough
			case 0:
				if diff := errdiff.Substring(err, tt.wantErrSubstr); diff != "" {
					t.Fatalf("%s", diff)
				}
			default:
				t.Fatalf("got multiple errors: %v", errs)
			}
		})
	}
}

func TestModulesTotalProcess(t *testing.T) {
	tests := []struct {
		desc    string
		inMods  map[string]string
		wantErr bool
	}{{
		desc: "import with deviation",
		inMods: map[string]string{
			"dev": `
				module dev {
					prefix d;
					namespace "urn:d";
					import sys { prefix sys; }

					revision 01-01-01 { description "the start of time"; }

					deviation /sys:sys/sys:hostname {
						deviate not-supported;
					}
				}`,
			"sys": `
				module sys {
					prefix s;
					namespace "urn:s";

					revision 01-01-01 { description "the start of time"; }

					container sys { leaf hostname { type string; } }
				}`,
		},
	}}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			ms := NewModules()

			for n, m := range tt.inMods {
				if err := ms.Parse(m, n); err != nil {
					t.Fatalf("cannot parse module %s, err: %v", n, err)
				}
			}

			errs := ms.Process()
			switch {
			case len(errs) == 0 && tt.wantErr:
				t.Fatalf("did not get expected errors, got: %v, wantErr: %v", errs, tt.wantErr)
			case len(errs) != 0 && !tt.wantErr:
				t.Fatalf("got unexpected errors, got: %v, wantErr: %v", errs, tt.wantErr)
			}
		})
	}
}

func revisionModule(revision, pattern string) string {
	if revision != "" {
		revision = "revision " + revision + ";"
	}
	return fmt.Sprintf(`module revision-test {
		namespace "urn:revision-test";
		prefix rt;
		%s
		typedef uri { type string { pattern "%s"; } }
	}`, revision, pattern)
}

func writeRevisionFile(t *testing.T, dir, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name+".yang"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestModuleRevisionImportOrder(t *testing.T) {
	for _, policy := range []string{"latest", "bare", "search-path", "no-revision"} {
		defaultRevision := "2013-07-15"
		if policy == "latest" {
			defaultRevision = "2025-12-22"
		} else if policy == "no-revision" {
			defaultRevision = ""
		}
		for _, lookupOrder := range []string{"pinned-first", "unpinned-first", "process"} {
			t.Run(fmt.Sprintf("%s/%s", policy, lookupOrder),
				func(t *testing.T) {
					dir := t.TempDir()
					writeRevisionFile(t, dir, "revision-test@2013-07-15",
						revisionModule("2013-07-15", "old"))
					writeRevisionFile(t, dir, "revision-test@2025-12-22",
						revisionModule("2025-12-22", "new"))
					if policy == "bare" || policy == "no-revision" {
						// A bare filename takes precedence over dated files, even newer ones.
						writeRevisionFile(t, dir, "revision-test",
							revisionModule(defaultRevision, "old"))
					}
					ms := NewModules()
					if policy == "search-path" {
						first := t.TempDir()
						writeRevisionFile(t, first, "revision-test@2013-07-15",
							revisionModule("2013-07-15", "old"))
						ms.AddPath(first)
					}
					ms.AddPath(dir)
					for _, name := range []string{"unpinned", "pinned"} {
						revision := ""
						if name == "pinned" {
							revision = "revision-date 2013-07-15;"
						}
						data := fmt.Sprintf(`module %s {
							namespace "urn:%s"; prefix local;
							import revision-test { prefix rt; %s }
							leaf url { type rt:uri; }
						}`, name, name, revision)
						if err := ms.Parse(data, name+".yang"); err != nil {
							t.Fatal(err)
						}
					}
					order := []string{"unpinned", "pinned"}
					if lookupOrder == "pinned-first" {
						order = []string{"pinned", "unpinned"}
					}
					if lookupOrder != "process" {
						for _, name := range order {
							if ms.FindModule(ms.Modules[name].Import[0]) == nil {
								t.Fatalf("could not resolve %s import", name)
							}
						}
					}
					if errs := ms.Process(); len(errs) != 0 {
						t.Fatal(errs)
					}
					for name, revision := range map[string]string{
						"unpinned": defaultRevision,
						"pinned":   "2013-07-15",
					} {
						importer := ms.Modules[name]
						imported := importer.Import[0].Module
						if got := imported.Current(); got != revision {
							t.Errorf("%s import revision = %s, want %s", name, got, revision)
						}
						if got := FindModuleByPrefix(importer, "rt"); got != imported {
							t.Errorf("%s prefix lookup did not preserve its imported module", name)
						}
						pattern := "old"
						if revision == "2025-12-22" {
							pattern = "new"
						}
						got := ToEntry(importer).Dir["url"].Type.Pattern
						if len(got) != 1 || got[0] != pattern {
							t.Errorf("%s uri patterns = %v, want [%s]", name, got, pattern)
						}
					}
					// Loading a newer pinned revision must leave an older default intact.
					if ms.FindModule(&Import{
						Name: "revision-test", RevisionDate: &Value{Name: "2025-12-22"},
					}) == nil {
						t.Fatal("could not load newer pinned revision")
					}
					defaultKey := "revision-test"
					if defaultRevision != "" {
						defaultKey += "@" + defaultRevision
					}
					wantDefault := ms.Modules[defaultKey]
					if ms.Modules["revision-test"] != wantDefault {
						t.Error("bare module key does not refer to the selected default")
					}
					if ms.FindModuleByName("revision-test") != wantDefault {
						t.Error("loaded-module lookup did not prefer the selected default")
					}
					// Repeated lookups must reuse the parsed module, including when the
					// default is also the revision loaded by the pinned import.
					for range 2 {
						got := ms.FindModule(ms.Modules["unpinned"].Import[0])
						if got != wantDefault {
							t.Error("repeated unversioned lookup changed the default")
						}
						mod, err := ms.FindModuleByNamespace("urn:revision-test")
						if err != nil || mod != wantDefault {
							t.Errorf("namespace lookup = %v, %v; want selected default", mod, err)
						}
					}
				})
		}
	}
}

func TestModuleRevisionMustMatch(t *testing.T) {
	for _, bareRevision := range []string{"", "2013-07-15", "2025-12-22"} {
		for _, include := range []bool{false, true} {
			t.Run(fmt.Sprintf("bare=%s/include=%t", bareRevision, include), func(t *testing.T) {
				dir := t.TempDir()
				data := revisionModule(bareRevision, "bare")
				var requested Node = &Import{
					Name: "revision-test", RevisionDate: &Value{Name: "2013-07-15"},
				}
				if include {
					revision := ""
					if bareRevision != "" {
						revision = "revision " + bareRevision + ";"
					}
					data = fmt.Sprintf(`submodule revision-test {
						belongs-to parent { prefix p; } %s
					}`, revision)
					requested = &Include{
						Name: "revision-test", RevisionDate: &Value{Name: "2013-07-15"},
					}
				}
				writeRevisionFile(t, dir, "revision-test", data)
				ms := NewModules()
				ms.AddPath(dir)
				// Populate the bare cache first, as in the original failing lookup.
				if err := ms.Read("revision-test"); err != nil {
					t.Fatal(err)
				}
				got := ms.FindModule(requested)
				if bareRevision == "2013-07-15" {
					if got == nil || got.Current() != bareRevision {
						t.Fatalf("matching bare file was not reused: %v", got)
					}
				} else if got != nil {
					t.Fatalf("missing revision resolved to %s", got.FullName())
				}
			})
		}
	}
}

func TestModuleRevisionParsedDefault(t *testing.T) {
	ms := NewModules()
	// Parse explicitly supplies the default; later revisions do not replace it.
	for _, revision := range []string{"2025-12-22", "2013-07-15"} {
		if err := ms.Parse(revisionModule(revision, "parsed"), "parsed-"+revision); err != nil {
			t.Fatal(err)
		}
	}
	want := ms.Modules["revision-test@2025-12-22"]
	if got := ms.FindModule(&Import{Name: "revision-test"}); got != want {
		t.Fatalf("Parse-only default = %v, want supplied default", got)
	}
	if err := ms.Parse(revisionModule("2026-01-01", "later"), "later"); err != nil {
		t.Fatal(err)
	}
	if ms.Modules["revision-test"] != want {
		t.Error("loading another revision replaced the selected default")
	}
	if got := ms.FindModule(&Import{
		Name: "revision-test", RevisionDate: &Value{Name: "2026-01-01"},
	}); got == nil || got.Current() != "2026-01-01" {
		t.Error("later revision cannot be requested explicitly")
	}
	err := ms.Parse(revisionModule("2025-12-22", "duplicate"), "duplicate")
	if err == nil || !strings.Contains(err.Error(), "duplicate module") {
		t.Errorf("explicit duplicate Parse() error = %v", err)
	}
}

func TestModuleRevisionPinnedLoadDoesNotSetDefault(t *testing.T) {
	for _, readFile := range []bool{false, true} {
		for _, include := range []bool{false, true} {
			t.Run(fmt.Sprintf("read=%t/include=%t", readFile, include), func(t *testing.T) {
				dir := t.TempDir()
				for _, revision := range []string{"2013-07-15", "2025-12-22"} {
					data := revisionModule(revision, "uri")
					if include {
						data = fmt.Sprintf(`submodule revision-test {
							belongs-to parent { prefix p; } revision %s;
						}`, revision)
					}
					writeRevisionFile(t, dir, "revision-test@"+revision, data)
				}
				ms := NewModules()
				ms.AddPath(dir)
				m := ms.Modules
				var pinned Node = &Import{
					Name: "revision-test", RevisionDate: &Value{Name: "2013-07-15"},
				}
				var unpinned Node = &Import{Name: "revision-test"}
				if include {
					m = ms.SubModules
					pinned = &Include{
						Name: "revision-test", RevisionDate: &Value{Name: "2013-07-15"},
					}
					unpinned = &Include{Name: "revision-test"}
				}
				if readFile {
					if err := ms.Read("revision-test@2013-07-15"); err != nil {
						t.Fatal(err)
					}
				} else if ms.FindModule(pinned) == nil {
					t.Fatal("could not resolve pinned revision")
				}
				if m["revision-test@2013-07-15"] == nil {
					t.Fatal("pinned load did not cache its exact revision")
				}
				if ms.FindModuleByName("revision-test") != m["revision-test@2013-07-15"] {
					t.Error("loaded-module lookup did not find the pinned revision")
				}
				if m["revision-test"] != nil {
					t.Fatal("pinned load populated the default cache entry")
				}
				got := ms.FindModule(unpinned)
				if got == nil || got.Current() != "2025-12-22" {
					t.Fatalf("unversioned lookup did not discover the newest revision: %v", got)
				}
				if m["revision-test"] != got || m["revision-test@2025-12-22"] != got {
					t.Error("default and exact keys do not share the selected module")
				}
			})
		}
	}
}

func TestModuleRevisionGetModule(t *testing.T) {
	dir := t.TempDir()
	writeRevisionFile(t, dir, "revision-test@2013-07-15",
		revisionModule("2013-07-15", "old"))
	ms := NewModules()
	ms.AddPath(dir)
	if err := ms.Read("revision-test@2013-07-15"); err != nil {
		t.Fatal(err)
	}
	entry, errs := ms.GetModule("revision-test")
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	if want := ms.Modules["revision-test@2013-07-15"]; entry.Node != want {
		t.Error("GetModule did not reuse the revision already read")
	}
}

func TestModuleRevisionPinnedParent(t *testing.T) {
	dir := t.TempDir()
	writeRevisionFile(t, dir, "pinned-parent@2013-07-15", `module pinned-parent {
		namespace "urn:pinned-parent"; prefix p;
		revision 2013-07-15;
		include child;
		identity base;
	}`)
	writeRevisionFile(t, dir, "child", `submodule child {
		belongs-to pinned-parent { prefix p; }
		identity derived { base base; }
		leaf child { type identityref { base base; } }
	}`)
	ms := NewModules()
	ms.AddPath(dir)
	if err := ms.Read("pinned-parent@2013-07-15"); err != nil {
		t.Fatal(err)
	}
	if errs := ms.Process(); len(errs) != 0 {
		t.Fatal(errs)
	}
	child := ms.SubModules["child"]
	if _, err := FindNode(child, "/p:child"); err != nil {
		t.Fatal(err)
	}
	if got := ToEntry(child).Dir["child"].Namespace().Name; got != "urn:pinned-parent" {
		t.Errorf("submodule namespace = %q, want pinned parent's namespace", got)
	}
	if ms.Modules["pinned-parent"] != nil {
		t.Error("processing a pinned parent selected an unversioned default")
	}
}

func TestModuleRevisionNamespaceCache(t *testing.T) {
	dir := t.TempDir()
	writeRevisionFile(t, dir, "revision-test@2013-07-15",
		revisionModule("2013-07-15", "old"))
	writeRevisionFile(t, dir, "revision-test@2025-12-22",
		revisionModule("2025-12-22", "new"))
	ms := NewModules()
	ms.AddPath(dir)
	old := ms.FindModule(&Import{
		Name: "revision-test", RevisionDate: &Value{Name: "2013-07-15"},
	})
	if got, err := ms.FindModuleByNamespace("urn:revision-test"); err != nil || got != old {
		t.Fatalf("initial namespace lookup = %v, %v; want old revision", got, err)
	}
	current := ms.FindModule(&Import{Name: "revision-test"})
	if got, err := ms.FindModuleByNamespace("urn:revision-test"); err != nil || got != current {
		t.Errorf("namespace lookup retained an obsolete cached revision: %v, %v", got, err)
	}
	if err := ms.Parse(`module collision {
		namespace "urn:revision-test"; prefix c;
	}`, "collision"); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.FindModuleByNamespace("urn:revision-test"); err == nil {
		t.Error("namespace shared by different module names must remain an error")
	}
}

func TestModuleRevisionRevisionlessSubmodule(t *testing.T) {
	for _, pinnedFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("pinned-first=%t", pinnedFirst), func(t *testing.T) {
			dir := t.TempDir()
			for _, revision := range []string{"", "2013-07-15"} {
				name, declaration, pattern := "revision-child", "", "default"
				if revision != "" {
					name += "@" + revision
					declaration, pattern = "revision "+revision+";", "pinned"
				}
				writeRevisionFile(t, dir, name, fmt.Sprintf(`submodule revision-child {
					belongs-to revision-parent { prefix p; } %s
					typedef uri { type string { pattern "%s"; } }
					leaf chosen { type uri; }
				}`, declaration, pattern))
			}
			ms := NewModules()
			ms.AddPath(dir)
			if err := ms.Parse(`module revision-parent {
				namespace "urn:revision-parent"; prefix p;
				include revision-child;
			}`, "revision-parent.yang"); err != nil {
				t.Fatal(err)
			}
			request := ms.Modules["revision-parent"].Include[0]
			if !pinnedFirst && ms.FindModule(request) == nil {
				t.Fatal("could not load revisionless submodule")
			}
			if err := ms.Read("revision-child@2013-07-15"); err != nil {
				t.Fatal(err)
			}
			if errs := ms.Process(); len(errs) != 0 {
				t.Fatal(errs)
			}
			if request.Module.Current() != "" {
				t.Error("unversioned include did not select the revisionless submodule")
			}
			got := ToEntry(ms.Modules["revision-parent"]).Dir["chosen"].Type.Pattern
			if len(got) != 1 || got[0] != "default" {
				t.Errorf("included leaf patterns = %v, want [default]", got)
			}
			if ms.SubModules["revision-child"] != request.Module {
				t.Error("bare submodule key does not refer to the selected default")
			}
		})
	}
}

func TestModuleRevisionInvalidDefault(t *testing.T) {
	for _, submodule := range []bool{false, true} {
		for _, problem := range []string{"syntax", "statement", "name", "leaf-type"} {
			t.Run(fmt.Sprintf("submodule=%t/%s", submodule, problem), func(t *testing.T) {
				dir := t.TempDir()
				header := `module invalid-default { namespace "urn:invalid-default"; prefix d;`
				if submodule {
					header = `submodule invalid-default { belongs-to invalid-parent { prefix p; }`
				}
				writeRevisionFile(t, dir, "invalid-default@2013-07-15", header+` revision 2013-07-15; }`)
				data := header
				switch problem {
				case "statement":
					data += ` container partial {
						typedef partial { type identityref { base missing; } }
					}
						unsupported-statement invalid; }`
				case "name":
					data = strings.Replace(header, "invalid-default", "another-name", 1) + "}"
				case "leaf-type":
					data += ` leaf broken { type missing; } }`
				}
				writeRevisionFile(t, dir, "invalid-default", data)
				ms := NewModules()
				ms.AddPath(dir)
				if err := ms.Read("invalid-default@2013-07-15"); err != nil {
					t.Fatal(err)
				}
				link := `import invalid-default { prefix d; }`
				if submodule {
					link = `include invalid-default;`
				}
				if err := ms.Parse(`module invalid-parent {
					namespace "urn:invalid-parent"; prefix p; `+link+`
				}`, "invalid-parent.yang"); err != nil {
					t.Fatal(err)
				}
				for range 2 {
					if errs := ms.Process(); len(errs) == 0 {
						t.Fatal("invalid default was hidden by an already-loaded revision")
					}
				}
				if problem != "leaf-type" {
					writeRevisionFile(t, dir, "invalid-default", header+"}")
					if errs := ms.Process(); len(errs) != 0 {
						t.Fatalf("could not retry after correcting the source: %v", errs)
					}
				}
			})
		}
	}
}

func TestModuleRevisionRevisionlessIdentity(t *testing.T) {
	for _, inSubmodule := range []bool{false, true} {
		for _, pinnedFirst := range []bool{false, true} {
			t.Run(fmt.Sprintf("submodule=%t/pinned-first=%t", inSubmodule, pinnedFirst), func(t *testing.T) {
				dir := t.TempDir()
				for _, revision := range []string{"", "2013-07-15"} {
					name, declaration, child := "revision-test", "", "DEFAULT"
					if revision != "" {
						name += "@" + revision
						declaration, child = "revision "+revision+";", "PINNED"
					}
					identity := fmt.Sprintf("identity %s { base BASE; }", child)
					if revision == "" && inSubmodule {
						identity = "include revision-identities;"
						writeRevisionFile(t, dir, "revision-identities", `submodule revision-identities {
						belongs-to revision-test { prefix rt; }
						identity DEFAULT { base BASE; }
						leaf local-kind { type identityref { base BASE; } }
					}`)
					}
					writeRevisionFile(t, dir, name, fmt.Sprintf(`module revision-test {
					namespace "urn:revision-test"; prefix rt; %s
					identity BASE;
					%s
				}`, declaration, identity))
				}
				ms := NewModules()
				ms.AddPath(dir)
				for _, name := range []string{"unpinned", "pinned"} {
					revision := ""
					if name == "pinned" {
						revision = "revision-date 2013-07-15;"
					}
					if err := ms.Parse(fmt.Sprintf(`module %s {
					namespace "urn:%s"; prefix local;
					import revision-test { prefix rt; %s }
					typedef kind { type identityref { base rt:BASE; } }
					leaf chosen { type kind; }
				}`, name, name, revision), name+".yang"); err != nil {
						t.Fatal(err)
					}
				}
				order := []string{"unpinned", "pinned"}
				if pinnedFirst {
					order = []string{"pinned", "unpinned"}
				}
				for _, name := range order {
					if ms.FindModule(ms.Modules[name].Import[0]) == nil {
						t.Fatalf("could not resolve %s import", name)
					}
				}
				for range 2 {
					if errs := ms.Process(); len(errs) != 0 {
						t.Fatal(errs)
					}
					for name, child := range map[string]string{"unpinned": "DEFAULT", "pinned": "PINNED"} {
						importer := ms.Modules[name]
						base := ToEntry(importer).Dir["chosen"].Type.IdentityBase
						if RootNode(base) != importer.Import[0].Module {
							t.Errorf("%s identity base belongs to the wrong module revision", name)
						}
						if len(base.Values) != 1 || base.Values[0].Name != child {
							t.Errorf("%s identity values = %v, want only %s", name, base.Values, child)
						}
					}
				}
			})
		}
	}
}

func TestModuleRevisionRevisionlessProcessing(t *testing.T) {
	for _, pinnedFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("pinned-first=%t", pinnedFirst), func(t *testing.T) {
			dir := t.TempDir()
			for _, revision := range []string{"", "2013-07-15"} {
				name, declaration, marker := "revision-test", "", "default"
				if revision != "" {
					name += "@" + revision
					declaration, marker = "revision "+revision+";", "pinned"
				}
				writeRevisionFile(t, dir, name, fmt.Sprintf(`module revision-test {
					namespace "urn:revision-test"; prefix rt; %s
					container target {
						leaf flag { type string; default before; }
						choice selection { leaf value { type string; } }
					}
					augment "/rt:target" { leaf %s { type string; } }
					deviation "/rt:target/rt:flag" {
						deviate replace { default %s; }
					}
				}`, declaration, marker, marker))
			}
			ms := NewModules()
			ms.AddPath(dir)
			var revisionless *Module
			if !pinnedFirst {
				revisionless = ms.FindModule(&Import{Name: "revision-test"})
				if revisionless == nil {
					t.Fatal("could not load revisionless module")
				}
			}
			if err := ms.Read("revision-test@2013-07-15"); err != nil {
				t.Fatal(err)
			}
			if pinnedFirst {
				revisionless = ms.FindModule(&Import{Name: "revision-test"})
				if revisionless == nil {
					t.Fatal("could not load revisionless module")
				}
			}
			if errs := ms.Process(); len(errs) != 0 {
				t.Fatal(errs)
			}
			for marker, mod := range map[string]*Module{
				"default": revisionless,
				"pinned":  ms.Modules["revision-test@2013-07-15"],
			} {
				target := ToEntry(mod).Dir["target"]
				if target.Dir[marker] == nil {
					t.Errorf("%s module augment was not applied", marker)
				}
				if got := target.Dir["flag"].Default; len(got) != 1 || got[0] != marker {
					t.Errorf("%s module deviation default = %v, want [%s]", marker, got, marker)
				}
				if target.Dir["selection"].Dir["value"].Kind != CaseEntry {
					t.Errorf("%s module choice was not fixed up", marker)
				}
			}
		})
	}
}

func TestModuleRevisionRevisionlessRead(t *testing.T) {
	for _, pinnedFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("pinned-first=%t", pinnedFirst), func(t *testing.T) {
			dir := t.TempDir()
			writeRevisionFile(t, dir, "revision-test", revisionModule("", "default"))
			writeRevisionFile(t, dir, "revision-test@2013-07-15", revisionModule("2013-07-15", "pinned"))
			ms := NewModules()
			ms.AddPath(dir)
			if !pinnedFirst {
				if err := ms.Read("revision-test"); err != nil {
					t.Fatal(err)
				}
			}
			if err := ms.Read("revision-test@2013-07-15"); err != nil {
				t.Fatal(err)
			}
			if pinnedFirst && ms.Modules["revision-test"] != nil {
				t.Fatal("pinned read populated the bare name")
			}
			if err := ms.Parse(`module importer {
                namespace "urn:importer"; prefix i;
                import revision-test { prefix rt; }
                leaf uri { type rt:uri; }
            }`, "importer.yang"); err != nil {
				t.Fatal(err)
			}
			if errs := ms.Process(); len(errs) != 0 {
				t.Fatal(errs)
			}
			imported := ms.Modules["importer"].Import[0].Module
			if imported.Current() != "" {
				t.Fatalf("selected %s, want revisionless default", imported.FullName())
			}
			if ms.Modules["revision-test"] != imported {
				t.Error("bare name does not hold the selected default")
			}
			if got := ToEntry(ms.Modules["importer"]).Dir["uri"].Type.Pattern; len(got) != 1 || got[0] != "default" {
				t.Errorf("URI patterns = %v, want [default]", got)
			}
		})
	}
}
