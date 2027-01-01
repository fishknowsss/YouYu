// SPDX-License-Identifier: GPL-3.0-only
package structure

import (
	"errors"
	"reflect"
	"strings"
	"sync"
)

type proxyField struct {
	index    []int
	name     string
	optional bool
}

// Only immutable type information is shared. Never retain values, maps or
// credentials across proxy constructions.
var proxyFields sync.Map // reflect.Type -> []proxyField

func compileProxyFields(t reflect.Type) []proxyField {
	if t.PkgPath() != "github.com/metacubex/mihomo/adapter/outbound" {
		return nil
	}
	// The upstream decoder visits the top-level fields before the embedded
	// BasicOption. Other embedding and tag conventions use its general path.
	var fields []proxyField
	seen := map[string]bool{"type": true}
	for _, parent := range []int{-1, 0} {
		typ := t
		if parent == 0 {
			if t.NumField() == 0 || !t.Field(0).Anonymous {
				break
			}
			typ = t.Field(0).Type
		}
		for i := range typ.NumField() {
			f := typ.Field(i)
			if f.Anonymous {
				if parent == -1 && i == 0 && f.Type.Kind() == reflect.Struct && f.Tag.Get("proxy") == "" {
					continue
				}
				return nil
			}
			name, opt, _ := strings.Cut(f.Tag.Get("proxy"), ",")
			if name == "-" {
				continue
			}
			if name == "" || !f.IsExported() || (opt != "" && opt != "omitempty") || (f.Type.Kind() == reflect.Pointer && f.Type.Elem().Kind() == reflect.Struct) {
				return nil
			}
			key := DefaultKeyReplacer.Replace(strings.ToLower(name))
			if seen[key] {
				return nil
			}
			seen[key] = true
			index := f.Index
			if parent == 0 {
				index = []int{parent, i}
			}
			fields = append(fields, proxyField{index, name, opt == "omitempty"})
		}
	}
	return fields
}

func (d *Decoder) decodeProxy(src map[string]any, dst reflect.Value) (bool, error) {
	if _, ok := src["type"]; !ok || d.option.TagName != "proxy" || d.option.KeyReplacer != DefaultKeyReplacer {
		return false, nil
	}
	typ := dst.Type()
	cached, ok := proxyFields.Load(typ)
	if !ok {
		cached, _ = proxyFields.LoadOrStore(typ, compileProxyFields(typ))
	}
	fields := cached.([]proxyField)
	if fields == nil {
		return false, nil
	}
	// Reject non-exact, missing or unknown keys before writing anything. This
	// preserves case folding, aliases, required-field errors and future tags.
	matches := 1
	for _, f := range fields {
		if _, present := src[f.name]; present {
			matches++
		} else if !f.optional {
			return false, nil
		}
	}
	if matches != len(src) {
		return false, nil
	}
	var problems []string
	for _, f := range fields {
		if v, present := src[f.name]; present {
			if err := d.decode(f.name, v, dst.FieldByIndex(f.index)); err != nil {
				problems = append(problems, err.Error())
			}
		}
	}
	if len(problems) > 0 {
		return true, errors.New(strings.Join(problems, ","))
	}
	return true, nil
}
