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

func TestModuleRevisionPublicAliases(t *testing.T) {
	for _, readFile := range []bool{false, true} {
		for _, submodule := range []bool{false, true} {
			t.Run(fmt.Sprintf("read=%t/submodule=%t", readFile, submodule), func(t *testing.T) {
				dir := t.TempDir()
				ms := NewModules()
				ms.AddPath(dir)
				m := ms.Modules
				if submodule {
					m = ms.SubModules
				}
				sources := map[string]string{}
				load := func(revision string) error {
					name := "revision-test@" + revision
					if readFile {
						return ms.Read(name)
					}
					return ms.Parse(sources[revision], name+".yang")
				}
				for _, tc := range []struct{ revision, wantAlias string }{
					{"2013-07-15", "2013-07-15"},
					{"2025-12-22", "2025-12-22"},
					{"2010-09-24", "2025-12-22"},
				} {
					data := revisionModule(tc.revision, "uri")
					if submodule {
						data = fmt.Sprintf(`submodule revision-test {
							belongs-to parent { prefix p; } revision %s;
						}`, tc.revision)
					}
					sources[tc.revision] = data
					writeRevisionFile(t, dir, "revision-test@"+tc.revision, data)
					if err := load(tc.revision); err != nil {
						t.Fatal(err)
					}
					if m["revision-test@"+tc.revision] == nil {
						t.Fatalf("exact revision %s was not exposed", tc.revision)
					}
					if m["revision-test"] != m["revision-test@"+tc.wantAlias] {
						t.Errorf("loading %s did not preserve alias %s", tc.revision, tc.wantAlias)
					}
				}
				before := m["revision-test"]
				err := load("2025-12-22")
				if err == nil || !strings.Contains(err.Error(), "duplicate") {
					t.Errorf("repeated explicit load error = %v, want duplicate", err)
				}
				if m["revision-test"] != before {
					t.Error("duplicate load changed the public alias")
				}
			})
		}
	}
}

func TestModuleRevisionSeededMaps(t *testing.T) {
	// Existing callers can seed the exported maps without using NewModules.
	name := "api-seeded-module"
	mod := &Module{Name: name}
	sub := &Module{Name: name, BelongsTo: &BelongsTo{Name: "parent"}}
	ms := &Modules{
		Modules:    map[string]*Module{name: mod},
		SubModules: map[string]*Module{name: sub},
	}
	if ms.FindModule(&Import{Name: name}) != mod {
		t.Error("could not resolve the seeded module")
	}
	if ms.FindModule(&Include{Name: name}) != sub {
		t.Error("could not resolve the seeded submodule")
	}
}

func TestModuleRevisionImportOrder(t *testing.T) {
	for _, policy := range []string{"latest", "bare", "search-path"} {
		defaultRevision := "2013-07-15"
		if policy == "latest" {
			defaultRevision = "2025-12-22"
		}
		for _, lookupOrder := range []string{"pinned-first", "unpinned-first", "process"} {
			t.Run(fmt.Sprintf("%s/%s", policy, lookupOrder),
				func(t *testing.T) {
					dir := t.TempDir()
					writeRevisionFile(t, dir, "revision-test@2013-07-15",
						revisionModule("2013-07-15", "old"))
					writeRevisionFile(t, dir, "revision-test@2025-12-22",
						revisionModule("2025-12-22", "new"))
					if policy == "bare" {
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
					// A pinned load updates the public alias without replacing the
					// revision already selected for unversioned imports.
					if ms.FindModule(&Import{
						Name: "revision-test", RevisionDate: &Value{Name: "2025-12-22"},
					}) == nil {
						t.Fatal("could not load newer pinned revision")
					}
					wantDefault := ms.Modules["revision-test@"+defaultRevision]
					wantAlias := ms.Modules["revision-test@2025-12-22"]
					if ms.Modules["revision-test"] != wantAlias {
						t.Error("public alias does not refer to the newest loaded revision")
					}
					// Repeated lookups must reuse the parsed module, including when the
					// default is also the revision loaded by the pinned import.
					for range 2 {
						got := ms.FindModule(&Import{Name: "revision-test"})
						if got != wantDefault {
							t.Error("repeated unversioned lookup changed the default")
						}
						if FindModuleByPrefix(ms.Modules["unpinned"], "rt") != wantDefault {
							t.Error("updating the public alias changed the imported module")
						}
						mod, err := ms.FindModuleByNamespace("urn:revision-test")
						if err != nil || mod != wantAlias {
							t.Errorf("namespace lookup = %v, %v; want public alias", mod, err)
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
	for _, revision := range []string{"2013-07-15", "2025-12-22"} {
		if err := ms.Parse(revisionModule(revision, "parsed"), "parsed-"+revision); err != nil {
			t.Fatal(err)
		}
	}
	want := ms.Modules["revision-test@2025-12-22"]
	if got := ms.FindModule(&Import{Name: "revision-test"}); got != want {
		t.Fatalf("Parse-only default = %v, want newest parsed revision", got)
	}
	if err := ms.Parse(revisionModule("2026-01-01", "later"), "later"); err != nil {
		t.Fatal(err)
	}
	if ms.Modules["revision-test"] != ms.Modules["revision-test@2026-01-01"] {
		t.Error("Parse did not update the public alias to the newest revision")
	}
	if ms.FindModule(&Import{Name: "revision-test"}) != want {
		t.Error("loading another revision replaced the selected import default")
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

func TestModuleRevisionPinnedLoadDoesNotChooseImportDefault(t *testing.T) {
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
				if m["revision-test"] != m["revision-test@2013-07-15"] {
					t.Fatal("pinned load did not preserve the public bare-name alias")
				}
				got := ms.FindModule(unpinned)
				if got == nil || got.Current() != "2025-12-22" {
					t.Fatalf("unversioned lookup did not discover the newest revision: %v", got)
				}
				if m["revision-test"] != got || m["revision-test@2025-12-22"] != got {
					t.Error("public alias and exact keys do not share the newest module")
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
	selected := ms.FindModule(&Import{Name: "revision-test"})
	writeRevisionFile(t, dir, "revision-test@2025-12-22",
		revisionModule("2025-12-22", "new"))
	if err := ms.Read("revision-test@2025-12-22"); err != nil {
		t.Fatal(err)
	}
	entry, errs := ms.GetModule("revision-test")
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	if want := ms.Modules["revision-test@2025-12-22"]; entry.Node != want {
		t.Error("GetModule did not return the public newest-loaded alias")
	}
	if ms.FindModule(&Import{Name: "revision-test"}) != selected {
		t.Error("GetModule changed the selected import revision")
	}
}

func TestModuleRevisionBundledSource(t *testing.T) {
	dir := t.TempDir()
	writeRevisionFile(t, dir, "bundled", `module bundled {
		namespace "urn:bundled"; prefix b; revision 2013-07-15;
		import bundled-types { prefix t; }
		leaf url { type t:uri; }
	}
	module bundled-types {
		namespace "urn:bundled-types"; prefix t; revision 2013-07-15;
		typedef uri { type string; }
	}`)
	ms := NewModules()
	ms.AddPath(dir)
	if ms.FindModule(&Import{Name: "bundled"}) == nil {
		t.Fatal("could not load bundled source")
	}
	if ms.Modules["bundled-types"] == nil {
		t.Fatal("lookup did not load the other module supplied by the same source")
	}
	if errs := ms.Process(); len(errs) != 0 {
		t.Fatal(errs)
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
	if ms.Modules["pinned-parent"] != ms.Modules["pinned-parent@2013-07-15"] {
		t.Error("processing a pinned parent did not preserve its public alias")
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
