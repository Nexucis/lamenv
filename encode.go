package lamenv

import (
	"encoding"
	"math"
	"os"
	"reflect"
	"slices"
	"strconv"
	"time"
	"unsafe"
)

// cycleKey identifies a pointer, a map or a slice that Marshal is writing. The type is part of the key, so that a
// pointer to a struct and a pointer to its first field, which have the same address, are told apart. The length is
// only used for a slice: a shorter slice of the same array is another value.
type cycleKey struct {
	ptr unsafe.Pointer
	len int
	typ reflect.Type
}

// enter adds the pointer, the map or the slice v to seen, and returns a func that removes it. It returns an
// *UnsupportedValueError when v is already in seen, that is when v refers to itself.
func enter(v reflect.Value, seen map[cycleKey]struct{}) (func(), error) {
	key := cycleKey{ptr: v.UnsafePointer(), typ: v.Type()}
	if v.Kind() == reflect.Slice {
		key.len = v.Len()
	}
	if _, ok := seen[key]; ok {
		return nil, &UnsupportedValueError{Value: v, Str: "encountered a cycle via " + v.Type().String()}
	}
	seen[key] = struct{}{}
	return func() { delete(seen, key) }, nil
}

// encode writes value. seen holds the pointers, maps and slices on the path from the object down to value.
// It follows every pointer of a chain, like a **int, and writes the value the chain ends with.
func (l *Lamenv) encode(value reflect.Value, parts []string, seen map[cycleKey]struct{}) error {
	v := value
	// ptr will be used to try if the value is implementing the interface Marshaler.
	// if it's the case then, the implementation of the interface has the priority.
	ptr := value
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil
		}
		leave, err := enter(v, seen)
		if err != nil {
			return err
		}
		defer leave()
		if v.Elem().Kind() == reflect.Pointer {
			// Like the method decode, every pointer of a chain is followed, and the last one is tested for the
			// interfaces. v is in seen, so a chain of values coming back to v, like p = &p, returns an
			// *UnsupportedValueError, and a nil pointer on the way writes nothing.
			return l.encode(v.Elem(), parts, seen)
		}
		v = v.Elem()
	} else {
		ptr = reflect.New(v.Type())
		ptr.Elem().Set(v)
	}

	if p, ok := reflect.TypeAssert[Marshaler](ptr); ok {
		// The method gets a copy, because it may keep the parts or change them, while the library appends to the
		// same slice for the next fields. slices.Clone keeps a nil slice nil and an empty one empty.
		return p.MarshalEnv(slices.Clone(parts))
	}

	if p, ok := reflect.TypeAssert[encoding.TextMarshaler](ptr); ok {
		raw, err := p.MarshalText()
		if err != nil {
			return err
		}
		return os.Setenv(buildEnvVariable(parts), string(raw))
	}

	// the kinds that Unmarshal doesn't read, like a complex or an interface, write nothing.
	switch k := v.Kind(); {
	case k == reflect.Map:
		if err := l.encodeMap(v, parts, seen); err != nil {
			return err
		}
	case k == reflect.Slice, k == reflect.Array:
		if err := l.encodeSlice(v, parts, seen); err != nil {
			return err
		}
	case k == reflect.Struct:
		if err := l.encodeStruct(v, parts, seen); err != nil {
			return err
		}
	case isNativeKind(k):
		return l.encodeNative(v, buildEnvVariable(parts))
	}
	return nil
}

func (l *Lamenv) encodeNative(value reflect.Value, input string) error {
	return os.Setenv(input, nativeToString(value))
}

func (l *Lamenv) encodeSlice(value reflect.Value, parts []string, seen map[cycleKey]struct{}) error {
	if value.Kind() == reflect.Slice && value.IsNil() {
		return nil
	}
	if value.Kind() == reflect.Slice && value.Len() > 0 {
		leave, err := enter(value, seen)
		if err != nil {
			return err
		}
		defer leave()
	}
	// The length is read at each iteration on purpose: a marshaler may shrink the slice.
	for i := 0; i < value.Len(); i++ {
		if err := l.encode(value.Index(i), append(parts, strconv.Itoa(i)), seen); err != nil {
			return err
		}
	}
	return nil
}

func (l *Lamenv) encodeMap(value reflect.Value, parts []string, seen map[cycleKey]struct{}) error {
	if value.IsNil() {
		return nil
	}
	leave, err := enter(value, seen)
	if err != nil {
		return err
	}
	defer leave()
	iter := value.MapRange()
	for iter.Next() {
		k := iter.Key()
		v := iter.Value()
		if err := l.encode(v, append(parts, nativeToString(k)), seen); err != nil {
			return err
		}
	}
	return nil
}

func (l *Lamenv) encodeStruct(value reflect.Value, parts []string, seen map[cycleKey]struct{}) error {
	for i := range value.NumField() {
		field := value.Field(i)
		fieldType := value.Type().Field(i)
		if len(fieldType.PkgPath) > 0 {
			// the field is not exported, so no need to look at it as we won't be able to set it in a later stage
			continue
		}
		tag := l.fieldTag(fieldType)
		if tag.ignored {
			continue
		}
		if tag.inline {
			if err := l.encode(field, parts, seen); err != nil {
				return err
			}
			continue
		}
		if tag.omitempty && isZero(field) {
			continue
		}

		if err := l.encode(value.Field(i), append(parts, tag.name), seen); err != nil {
			return err
		}
	}
	return nil
}

// isZeroer is implemented by the types that decide by themselves if they are zero, like time.Time.
type isZeroer interface {
	IsZero() bool
}

var (
	isZeroerType      = reflect.TypeFor[isZeroer]()
	marshalerType     = reflect.TypeFor[Marshaler]()
	textMarshalerType = reflect.TypeFor[encoding.TextMarshaler]()
)

// isZero reports whether v is zero for the option omitempty: by its method IsZero when it has one,
// else by its kind. After a panicking IsZero, a struct is checked by its exported fields, and an array
// by its elements, even when encode writes it as a whole.
func isZero(v reflect.Value) bool {
	zero, ok, panicked := zeroByMethod(v)
	if ok {
		return zero
	}
	kind := v.Kind()
	switch kind {
	case reflect.String:
		return len(v.String()) == 0
	case reflect.Interface:
		// An interface holding a nil pointer is zero, like the nil pointer.
		return v.IsNil() || v.Elem().Kind() == reflect.Pointer && v.Elem().IsNil()
	case reflect.Pointer:
		return v.IsNil()
	case reflect.Slice:
		return v.Len() == 0
	case reflect.Map:
		return v.Len() == 0
	case reflect.Array:
		if !panicked && writtenWhole(v.Type()) {
			// MarshalEnv or MarshalText writes the elements, with their unexported fields.
			return v.IsZero()
		}
		for i := range v.Len() {
			if !isZero(v.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Int,
		reflect.Int8,
		reflect.Int16,
		reflect.Int32,
		reflect.Int64:
		return v.Int() == 0
	case reflect.Float32,
		reflect.Float64:
		return v.Float() == 0
	case reflect.Uint,
		reflect.Uint8,
		reflect.Uint16,
		reflect.Uint32,
		reflect.Uint64,
		reflect.Uintptr:
		return v.Uint() == 0
	case reflect.Bool:
		return !v.Bool()
	case reflect.Struct:
		vt := v.Type()
		if !panicked && writtenWhole(vt) {
			// MarshalEnv or MarshalText also writes the unexported fields, like the address in a netip.Addr.
			return v.IsZero()
		}
		for i := range v.NumField() {
			if len(vt.Field(i).PkgPath) > 0 {
				continue // Private field
			}
			if !isZero(v.Field(i)) {
				return false
			}
		}
		return true
	}
	return false
}

// zeroByMethod returns what the method IsZero of v returns, with ok true, when v has one.
// For an interface, it looks at the value the interface holds.
// Like encode with MarshalEnv and MarshalText, it also looks at the methods of a pointer to v:
// as encoding/json's omitzero does, it calls them on v when v is addressable, else on a copy.
// ok is false for a nil pointer, without calling IsZero: a value method like time.Time.IsZero panics
// when it's called through a nil pointer. panicked is true, with ok false, when IsZero panicked.
func zeroByMethod(v reflect.Value) (zero, ok, panicked bool) {
	if v.Kind() == reflect.Interface {
		if v.IsNil() {
			return false, false, false
		}
		v = v.Elem()
	}
	if v.Kind() == reflect.Pointer && v.IsNil() {
		return false, false, false
	}
	if !v.CanInterface() {
		return false, false, false
	}
	if !v.Type().Implements(isZeroerType) {
		if !reflect.PointerTo(v.Type()).Implements(isZeroerType) {
			return false, false, false
		}
		if !v.CanAddr() {
			addressable := reflect.New(v.Type()).Elem()
			addressable.Set(v)
			v = addressable
		}
		v = v.Addr()
	}
	z, implemented := reflect.TypeAssert[isZeroer](v)
	if !implemented {
		return false, false, false
	}
	// IsZero panics when it's promoted through an embedded nil pointer or nil interface, like in a struct
	// embedding a nil *time.Time. As fmt does with a method String that panics, recover, so that the caller
	// checks the value by its kind instead, a struct by its exported fields as master did: a MarshalText
	// promoted through the same nil pointer would panic if the struct were kept for its unexported fields.
	defer func() {
		if recover() != nil {
			zero, ok, panicked = false, false, true
		}
	}()
	return z.IsZero(), true, false
}

// writtenWhole reports whether encode writes a value of type t as a whole, with the method MarshalEnv
// or MarshalText of a pointer to it.
func writtenWhole(t reflect.Type) bool {
	pointer := reflect.PointerTo(t)
	return pointer.Implements(marshalerType) || pointer.Implements(textMarshalerType)
}

func nativeToString(value reflect.Value) string {
	switch value.Kind() {
	case reflect.String:
		return value.String()
	case reflect.Bool:
		return strconv.FormatBool(value.Bool())
	case reflect.Int,
		reflect.Int8,
		reflect.Int16,
		reflect.Int32,
		reflect.Int64:
		if value.Type() == durationType {
			return time.Duration(value.Int()).String()
		}
		return strconv.FormatInt(value.Int(), 10)
	case reflect.Uint,
		reflect.Uint8,
		reflect.Uint16,
		reflect.Uint32,
		reflect.Uint64:
		return strconv.FormatUint(value.Uint(), 10)
	case reflect.Float32,
		reflect.Float64:
		return formatFloat(value.Float(), value.Type().Bits())
	}
	return ""
}

// formatFloat returns the text of f with the fewest digits that read back as the same value in a float of the
// given size. Like encoding/json, it uses an exponent when the absolute value of f is below 1e-6 or at least
// 1e21, and it compares at the size of the float, so that float32(1e-6) is written 0.000001, and not 1e-06.
// Unlike encoding/json, it keeps the leading zero of a one-digit exponent, like 1e-07.
func formatFloat(f float64, bits int) string {
	format := byte('f')
	abs := math.Abs(f)
	if abs != 0 {
		var small, large bool
		if bits == 32 {
			small, large = float32(abs) < 1e-6, float32(abs) >= 1e21
		} else {
			small, large = abs < 1e-6, abs >= 1e21
		}
		if small || large {
			format = 'e'
		}
	}
	return strconv.FormatFloat(f, format, -1, bits)
}
