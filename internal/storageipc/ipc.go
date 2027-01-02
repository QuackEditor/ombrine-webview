// Package storageipc bounds the storage backend's transport envelope.
package storageipc

import (
	"encoding/json"
	"errors"
	"reflect"
)

const MaxBytes = 2 << 20

var ErrLimit = errors.New("storage transport limit")

type Call func(string, uint64, ...any) ([]json.RawMessage, error)
type Request struct {
	Method string
	Handle uint64
	Args   []json.RawMessage
}
type Reply struct {
	Values        []json.RawMessage
	Name, Message string
}

// Check charges containers and strings before serialization. It also bounds nesting.
func Check(v any) bool { n := 0; return check(reflect.ValueOf(v), 0, &n) }

// Measure conservatively accounts a retained transport value before storing it.
func Measure(v any) (int, error) {
	n := 0
	if !check(reflect.ValueOf(v), 0, &n) {
		return 0, ErrLimit
	}
	return n, nil
}
func check(v reflect.Value, d int, n *int) bool {
	if d > 64 || *n > MaxBytes {
		return false
	}
	*n += 16
	if !v.IsValid() {
		return true
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if !v.IsNil() {
			return check(v.Elem(), d+1, n)
		}
	case reflect.String:
		*n += 6 * v.Len()
	case reflect.Slice, reflect.Array:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			*n += 2 * v.Len()
		} else {
			if v.Len() > MaxBytes/16 {
				return false
			}
			for i := 0; i < v.Len(); i++ {
				if !check(v.Index(i), d+1, n) {
					return false
				}
			}
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if !check(v.Field(i), d+1, n) {
				return false
			}
		}
	}
	return *n <= MaxBytes
}
func Encode(v any) ([]byte, error) {
	if !Check(v) {
		return nil, ErrLimit
	}
	b, e := json.Marshal(v)
	if len(b) > MaxBytes {
		return nil, ErrLimit
	}
	return b, e
}
func Decode(b []byte, v any) error {
	if len(b) > MaxBytes {
		return ErrLimit
	}
	depth := 0
	nodes := 0
	str, esc := false, false
	for _, c := range b {
		if str {
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == '"' {
				str = false
			}
			continue
		}
		if c == ',' {
			nodes++
			if nodes > 10000 {
				return ErrLimit
			}
		}
		if c == '"' {
			str = true
		} else if c == '{' || c == '[' {
			depth++
			if depth > 64 {
				return ErrLimit
			}
		} else if c == '}' || c == ']' {
			depth--
		}
	}
	return json.Unmarshal(b, v)
}
func Invoke(target any, method string, args []json.RawMessage) (values []json.RawMessage, err error) {
	defer func() {
		if recover() != nil {
			values = nil
			err = ErrLimit
		}
	}()
	m := reflect.ValueOf(target).MethodByName(method)
	if !m.IsValid() || m.Type().NumIn() != len(args) {
		return nil, ErrLimit
	}
	in := make([]reflect.Value, len(args))
	for i, b := range args {
		p := reflect.New(m.Type().In(i))
		if err := Decode(b, p.Interface()); err != nil {
			return nil, err
		}
		if !valid(p.Elem(), 0) {
			return nil, ErrLimit
		}
		in[i] = p.Elem()
	}
	out := m.Call(in)
	vals := make([]json.RawMessage, 0, len(out))
	for _, v := range out {
		if v.Type().Implements(reflect.TypeFor[error]()) {
			if !v.IsNil() {
				return nil, v.Interface().(error)
			}
			continue
		}
		b, e := Encode(v.Interface())
		if e != nil {
			return nil, e
		}
		vals = append(vals, b)
	}
	return vals, nil
}
func Value[T any](v []json.RawMessage, i int) (out T) {
	if i < len(v) {
		_ = Decode(v[i], &out)
	}
	return
}

func valid(v reflect.Value, d int) bool {
	if d > 64 {
		return false
	}
	if !v.IsValid() {
		return true
	}
	if (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) && v.IsNil() {
		return true
	}
	if v.CanInterface() {
		if x, ok := v.Interface().(interface{ ValidRemote() bool }); ok && !x.ValidRemote() {
			return false
		}
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			return valid(v.Elem(), d+1)
		}
	case reflect.Slice, reflect.Array:
		if v.Len() > 1<<20 {
			return false
		}
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return true
		}
		for i := 0; i < v.Len(); i++ {
			if !valid(v.Index(i), d+1) {
				return false
			}
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if !valid(v.Field(i), d+1) {
				return false
			}
		}
	}
	return true
}
