package lamenv

import (
	"encoding"
	"math"
	"os"
	"reflect"
	"strconv"
	"time"
)

func (l *Lamenv) encode(value reflect.Value, parts []string) error {
	v := value
	// ptr will be used to try if the value is implementing the interface Marshaler.
	// if it's the case then, the implementation of the interface has the priority.
	ptr := value
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	} else {
		ptr = reflect.New(v.Type())
		ptr.Elem().Set(v)
	}

	if p, ok := ptr.Interface().(Marshaler); ok {
		return p.MarshalEnv(append([]string(nil), parts...))
	}

	if p, ok := ptr.Interface().(encoding.TextMarshaler); ok {
		raw, err := p.MarshalText()
		if err != nil {
			return err
		}
		return os.Setenv(buildEnvVariable(parts), string(raw))
	}

	// the kinds that Unmarshal doesn't read, like a complex or an interface, write nothing.
	switch k := v.Kind(); {
	case k == reflect.Map:
		if err := l.encodeMap(v, parts); err != nil {
			return err
		}
	case k == reflect.Slice, k == reflect.Array:
		if err := l.encodeSlice(v, parts); err != nil {
			return err
		}
	case k == reflect.Struct:
		if err := l.encodeStruct(v, parts); err != nil {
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

func (l *Lamenv) encodeSlice(value reflect.Value, parts []string) error {
	if value.Kind() == reflect.Slice && value.IsNil() {
		return nil
	}
	for i := 0; i < value.Len(); i++ {
		if err := l.encode(value.Index(i), append(parts, strconv.Itoa(i))); err != nil {
			return err
		}
	}
	return nil
}

func (l *Lamenv) encodeMap(value reflect.Value, parts []string) error {
	if value.IsNil() {
		return nil
	}
	iter := value.MapRange()
	for iter.Next() {
		k := iter.Key()
		v := iter.Value()
		if err := l.encode(v, append(parts, nativeToString(k))); err != nil {
			return err
		}
	}
	return nil
}

func (l *Lamenv) encodeStruct(value reflect.Value, parts []string) error {
	for i := 0; i < value.NumField(); i++ {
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
			if err := l.encode(field, parts); err != nil {
				return err
			}
			continue
		}
		if tag.omitempty && isZero(field) {
			continue
		}

		if err := l.encode(value.Field(i), append(parts, tag.name)); err != nil {
			return err
		}
	}
	return nil
}

// isZeroer is implemented by the types that decide by themselves if they are zero, like time.Time.
type isZeroer interface {
	IsZero() bool
}

func isZero(v reflect.Value) bool {
	if v.CanInterface() {
		if z, ok := v.Interface().(isZeroer); ok {
			// A nil pointer is zero, also when an interface holds it, without calling IsZero:
			// a value method like time.Time.IsZero panics when it's called through a nil pointer.
			if v.Kind() == reflect.Interface {
				v = v.Elem()
			}
			if v.Kind() == reflect.Pointer && v.IsNil() {
				return true
			}
			return z.IsZero()
		}
	}
	kind := v.Kind()
	switch kind {
	case reflect.String:
		return len(v.String()) == 0
	case reflect.Interface,
		reflect.Pointer:
		return v.IsNil()
	case reflect.Slice:
		return v.Len() == 0
	case reflect.Map:
		return v.Len() == 0
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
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
		for i := 0; i < v.NumField(); i++ {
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

// formatFloat writes f with the shortest text that reads back as the same value in a float of the given size.
// Like encoding/json, it uses the exponent for the values below 1e-6 or from 1e21, but it keeps two digits
// in the exponent.
func formatFloat(f float64, bits int) string {
	format := byte('f')
	abs := math.Abs(f)
	if abs != 0 {
		if bits == 64 && (abs < 1e-6 || abs >= 1e21) || bits == 32 && (float32(abs) < 1e-6 || float32(abs) >= 1e21) {
			format = 'e'
		}
	}
	return strconv.FormatFloat(f, format, -1, bits)
}
