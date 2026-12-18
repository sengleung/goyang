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
	"sort"
	"sync"
)

// This file implements data structures and functions that relate to the
// identity type.

// identityDictionary stores a set of identities across all parsed Modules that
// have been resolved to be identified by their module and name.
type identityDictionary struct {
	mu sync.Mutex
	// dict is a global cache of identities keyed by
	// modulename:identityname, where modulename is the full name of the
	// module to which the identity belongs. If the identity were defined
	// in a submodule, then the parent module name is used instead.
	dict map[string]resolvedIdentity
}

// resolvedIdentity is an Identity that has been disambiguated.
type resolvedIdentity struct {
	Module   *Module
	Identity *Identity
}

// isEmpty determines whether the resolvedIdentity struct value is populated.
func (r resolvedIdentity) isEmpty() bool {
	return r.Module == nil && r.Identity == nil
}

// identityModule finds the including revision for a submodule. Its parent's
// public bare-name alias may point to a different revision.
func (mod *Module) identityModule() *Module {
	if mod.BelongsTo == nil {
		return mod
	}
	public := mod.Modules.FindModuleByName(mod.BelongsTo.Name)
	var owner *Module
	for _, candidate := range mod.Modules.Modules {
		if candidate.Name != mod.BelongsTo.Name || !includesSubmodule(candidate, mod, map[*Module]bool{}) {
			continue
		}
		if candidate == public {
			return candidate
		}
		if owner == nil || owner.FullName() < candidate.FullName() {
			owner = candidate
		}
	}
	if owner != nil {
		return owner
	}
	return public
}

func includesSubmodule(parent, submodule *Module, seen map[*Module]bool) bool {
	if parent == nil || seen[parent] {
		return false
	}
	seen[parent] = true
	for _, in := range parent.Include {
		if in.Module == submodule || includesSubmodule(in.Module, submodule, seen) {
			return true
		}
	}
	return false
}

// newResolvedIdentity creates a resolved identity from an identity and its
// owning module, and returns the revision-qualified module name and identity
// name along with the resolved identity. Submodule identities use their
// including module's revision.
func newResolvedIdentity(m *Module, i *Identity) (string, *resolvedIdentity) {
	r := &resolvedIdentity{
		Module:   m,
		Identity: i,
	}
	return fmt.Sprintf("%s:%s", m.FullName(), i.Name), r
}

func appendIfNotIn(ids []*Identity, chk *Identity) []*Identity {
	for _, id := range ids {
		if id == chk {
			return ids
		}
	}
	return append(ids, chk)
}

// addChildren adds identity r and all of its children to ids
// deterministically.
func addChildren(r *Identity, ids []*Identity) []*Identity {
	ids = appendIfNotIn(ids, r)

	// Iterate through the values of r.
	for _, ch := range r.Values {
		ids = addChildren(ch, ids)
	}
	return ids
}

// findIdentityBase returns the resolved identity that is corresponds to the
// baseStr string in the context of the module/submodule mod.
func (mod *Module) findIdentityBase(baseStr string) (*resolvedIdentity, []error) {
	return mod.findIdentityBaseInModule(baseStr, mod.identityModule())
}

func (mod *Module) findIdentityBaseInModule(baseStr string, owner *Module) (*resolvedIdentity, []error) {
	var base resolvedIdentity
	var ok bool
	var errs []error

	basePrefix, baseName := getPrefix(baseStr)
	rootPrefix := mod.GetPrefix()
	source := Source(mod)
	typeDict := mod.Modules.typeDict

	switch basePrefix {
	case "", rootPrefix:
		// This is a local identity which is defined within the current
		// module
		if owner == nil {
			return &base, []error{fmt.Errorf("%s: can't find parent module for identity base %s", source, baseStr)}
		}
		keyName := fmt.Sprintf("%s:%s", owner.FullName(), baseName)
		base, ok = typeDict.identities.dict[keyName]
		if !ok {
			errs = append(errs, fmt.Errorf("%s: can't resolve the local base %s as %s", source, baseStr, keyName))
		}
	default:
		// This is an identity which is defined within another module
		extmod := FindModuleByPrefix(mod, basePrefix)
		if extmod == nil {
			errs = append(errs,
				fmt.Errorf("%s: can't find external module with prefix %s", source, basePrefix))
			break
		}
		// The identity we are looking for is modulename:basename.
		if id, ok := typeDict.identities.dict[fmt.Sprintf("%s:%s", extmod.identityModule().FullName(), baseName)]; ok {
			base = id
			break
		}

		// Error if we did not find the identity that had the name specified in
		// the module it was expected to be in.
		if base.isEmpty() {
			errs = append(errs, fmt.Errorf("%s: can't resolve remote base %s", source, baseStr))
		}
	}
	return &base, errs
}

func (ms *Modules) resolveIdentities() []error {
	defer ms.typeDict.identities.mu.Unlock()
	ms.typeDict.identities.mu.Lock()

	var errs []error

	// Across all modules, read the identity values that have been extracted
	// from them, and compile them into a "fully resolved" map that means that
	// we can look them up based on the 'real' prefix of the module and the
	// name of the identity.
	for _, mod := range ms.Modules {
		for _, i := range mod.Identities() {
			keyName, r := newResolvedIdentity(mod, i)
			ms.typeDict.identities.dict[keyName] = *r
		}

		// Hoist up all identities in our included submodules.
		// We could just do a range on ms.SubModules, but that
		// might process a submodule that no module included.
		for _, in := range mod.Include {
			if in.Module == nil {
				continue
			}
			for _, i := range in.Module.Identities() {
				keyName, r := newResolvedIdentity(mod, i)
				ms.typeDict.identities.dict[keyName] = *r
			}
		}
	}

	// Now, we want to create for all identities a view of all of their children.
	// A child identity here means an inherited identity.
	//
	// We start by finding the direct children of all identities using the
	// 'base' statement.
	for _, i := range ms.typeDict.identities.dict {
		if i.Identity.Base != nil {
			// This identity inherits from one or more other identities.

			root := RootNode(i.Identity)
			for _, b := range i.Identity.Base {
				base, baseErr := root.findIdentityBaseInModule(b.asString(), i.Module)

				if baseErr != nil {
					errs = append(errs, baseErr...)
					continue
				}

				// Build up a list of direct children of this identity.
				base.Identity.Values = append(base.Identity.Values, i.Identity)
			}
		}
	}

	// Now, we can find all transitive identities by recursively populating
	// the children of each identity.
	for _, i := range ms.typeDict.identities.dict {
		newValues := []*Identity{}
		for _, j := range i.Identity.Values {
			newValues = addChildren(j, newValues)
		}
		sort.SliceStable(newValues, func(j, k int) bool {
			return newValues[j].Name < newValues[k].Name
		})
		i.Identity.Values = newValues
	}

	return errs
}
