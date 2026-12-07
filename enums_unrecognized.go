// SPDX-License-Identifier: Apache-2.0

package gemara

import (
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
)

// Unrecognized enum values are interned as negative integers (known values are >= 0)
// so they never match known constants while preserving the original string for round-trips.

// maxUnrecognizedPerType caps interned strings per enum type to bound memory on untrusted input.
const maxUnrecognizedPerType = 1024

type unrecognizedTable struct {
	mu    sync.RWMutex
	byRaw map[string]int
	raws  []string
}

var (
	unrecognizedMu     sync.Mutex
	unrecognizedTables = map[string]*unrecognizedTable{}
)

func tableFor(name string) *unrecognizedTable {
	unrecognizedMu.Lock()
	defer unrecognizedMu.Unlock()
	t, ok := unrecognizedTables[name]
	if !ok {
		t = &unrecognizedTable{byRaw: map[string]int{}}
		unrecognizedTables[name] = t
	}
	return t
}

// internUnrecognized returns the negative value standing for raw in the named
// enum type, allocating one on first sight.
func internUnrecognized(name, raw string) (int, error) {
	t := tableFor(name)

	t.mu.RLock()
	v, ok := t.byRaw[raw]
	t.mu.RUnlock()
	if ok {
		return v, nil
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	if v, ok := t.byRaw[raw]; ok {
		return v, nil
	}
	if len(t.raws) >= maxUnrecognizedPerType {
		return 0, fmt.Errorf("too many distinct unrecognized %s values (limit %d); rejecting %q", name, maxUnrecognizedPerType, raw)
	}
	t.raws = append(t.raws, raw)
	v = -len(t.raws)
	t.byRaw[raw] = v
	return v, nil
}

// unrecognizedString returns the original string for an unrecognized value.
func unrecognizedString(name string, v int) (string, bool) {
	if v >= 0 {
		return "", false
	}
	unrecognizedMu.Lock()
	t, ok := unrecognizedTables[name]
	unrecognizedMu.Unlock()
	if !ok {
		return "", false
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	i := -v - 1
	if i >= len(t.raws) {
		return "", false
	}
	return t.raws[i], true
}

func isUnrecognized(name string, v int) bool {
	_, ok := unrecognizedString(name, v)
	return ok
}

// UnknownEnumError reports an enum value not defined in [SchemaVersion].
type UnknownEnumError struct {
	Path          string
	Type          string
	Value         string
	SchemaVersion string
}

func (e *UnknownEnumError) Error() string {
	loc := ""
	if e.Path != "" {
		loc = " at " + e.Path
	}
	return fmt.Sprintf("unrecognized %s %q%s: not defined in Gemara schema %s; it may come from a newer schema version", e.Type, e.Value, loc, e.SchemaVersion)
}

// unrecognizedEnum is implemented by every enum type that can hold an
// unrecognized value.
type unrecognizedEnum interface {
	IsUnrecognized() bool
	enumTypeName() string
	String() string
}

var unrecognizedEnumType = reflect.TypeOf((*unrecognizedEnum)(nil)).Elem()

// CheckEnums returns an *[UnknownEnumError] (joined via [errors.Join]) for each unrecognized enum value in doc.
func CheckEnums(doc any) error {
	var errs []error
	walkEnums(reflect.ValueOf(doc), "", &errs, map[uintptr]bool{})
	return errors.Join(errs...)
}

func walkEnums(v reflect.Value, path string, errs *[]error, seen map[uintptr]bool) {
	if !v.IsValid() {
		return
	}
	if v.Type().Implements(unrecognizedEnumType) {
		if e, ok := v.Interface().(unrecognizedEnum); ok && e.IsUnrecognized() {
			*errs = append(*errs, &UnknownEnumError{
				Path:          strings.TrimPrefix(path, "."),
				Type:          e.enumTypeName(),
				Value:         e.String(),
				SchemaVersion: SchemaVersion,
			})
		}
		return
	}
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		// Guard against cycles through pointers.
		if seen[v.Pointer()] {
			return
		}
		seen[v.Pointer()] = true
		walkEnums(v.Elem(), path, errs, seen)
	case reflect.Interface:
		walkEnums(v.Elem(), path, errs, seen)
	case reflect.Struct:
		t := v.Type()
		for i := 0; i < v.NumField(); i++ {
			if !t.Field(i).IsExported() {
				continue
			}
			walkEnums(v.Field(i), path+"."+t.Field(i).Name, errs, seen)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			walkEnums(v.Index(i), fmt.Sprintf("%s[%d]", path, i), errs, seen)
		}
	case reflect.Map:
		// Visit keys in a stable order so the reported errors are deterministic.
		keys := v.MapKeys()
		sort.Slice(keys, func(i, j int) bool {
			return fmt.Sprint(keys[i].Interface()) < fmt.Sprint(keys[j].Interface())
		})
		for _, k := range keys {
			walkEnums(v.MapIndex(k), fmt.Sprintf("%s[%v]", path, k.Interface()), errs, seen)
		}
	}
}
