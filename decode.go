package lamenv

import (
	"encoding"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
)

const (
	omitempty = "omitempty"
	squash    = "squash"
	inline    = "inline"
)

var durationType = reflect.TypeOf(time.Duration(0))

func (l *Lamenv) decode(conf reflect.Value, parts []string) error {
	if stop, err := l.stopRecursion(conf.Type(), parts); stop || err != nil {
		return err
	}
	v := conf
	// ptr will be used to try if the value is implementing the interface Unmarshaler.
	// if it's the case then, the implementation of the interface has the priority.
	ptr := conf
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			// if the pointer is not initialized, then accessing to its element will return `reflect.invalid`
			// So we have to create a new instance of the pointer first
			v.Set(reflect.New(v.Type().Elem()))
			ptr = v
		}
		v = v.Elem()
	} else {
		ptr = reflect.New(v.Type())
		ptr.Elem().Set(v)
	}

	if p, ok := ptr.Interface().(Unmarshaler); ok {
		if err := l.asNewObject(func() error { return p.UnmarshalEnv(parts) }); err != nil {
			return err
		}
		// in case the method UnmarshalEnv() is setting some parameter in the struct, we have to save these changes
		v.Set(ptr.Elem())
		return nil
	}

	if p, ok := l.textUnmarshaler(ptr); ok {
		if variable, input, exist := lookupEnv(parts); exist {
			// remove the variable to avoid reusing it later
			delete(l.env, variable)
			if err := p.UnmarshalText([]byte(input)); err != nil {
				return err
			}

			// in case the method UnmarshalEnv() is setting some parameter in the struct, we have to save these changes
			v.Set(ptr.Elem())
		}
		return nil
	}

	switch v.Kind() {
	case reflect.Map:
		if err := l.decodeMap(v, parts); err != nil {
			return err
		}
	case reflect.Slice:
		if err := l.decodeSlice(v, parts); err != nil {
			return err
		}
	case reflect.Struct:
		if err := l.decodeStruct(v, parts); err != nil {
			return err
		}
	default:
		if variable, input, exist := lookupEnv(parts); exist {
			// remove the variable to avoid to reuse it later
			delete(l.env, variable)
			return l.decodeNative(v, input)
		}
	}
	return nil
}

func (l *Lamenv) decodeNative(v reflect.Value, input string) error {
	switch v.Kind() {
	case reflect.String:
		l.decodeString(v, input)
	case reflect.Bool:
		if err := l.decodeBool(v, input); err != nil {
			return err
		}
	case reflect.Int,
		reflect.Int8,
		reflect.Int16,
		reflect.Int32,
		reflect.Int64:
		if err := l.decodeInt(v, input); err != nil {
			return err
		}
	case reflect.Uint,
		reflect.Uint8,
		reflect.Uint16,
		reflect.Uint32,
		reflect.Uint64:
		if err := l.decodeUInt(v, input); err != nil {
			return err
		}
	case reflect.Float32,
		reflect.Float64:
		if err := l.decodeFloat(v, input); err != nil {
			return err
		}
	}
	return nil
}

func (l *Lamenv) decodeString(v reflect.Value, input string) {
	v.SetString(input)
}

func (l *Lamenv) decodeBool(v reflect.Value, input string) error {
	b, err := strconv.ParseBool(strings.TrimSpace(input))
	if err != nil {
		return err
	}
	v.SetBool(b)
	return nil
}

func (l *Lamenv) decodeInt(v reflect.Value, input string) error {
	if v.Type() == durationType {
		i, err := time.ParseDuration(strings.TrimSpace(input))
		if err != nil {
			return err
		}
		v.SetInt(int64(i))
	} else {
		i, err := strconv.ParseInt(strings.TrimSpace(input), 10, 0)
		if err != nil {
			return err
		}
		v.SetInt(i)
	}

	return nil
}

func (l *Lamenv) decodeUInt(v reflect.Value, input string) error {
	i, err := strconv.ParseUint(strings.TrimSpace(input), 10, 0)
	if err != nil {
		return err
	}
	v.SetUint(i)
	return nil
}

func (l *Lamenv) decodeFloat(v reflect.Value, input string) error {
	i, err := strconv.ParseFloat(strings.TrimSpace(input), 64)
	if err != nil {
		return err
	}
	v.SetFloat(i)
	return nil
}

// decodeSlice will support ony one syntax which is:
//
//	<PREFIX>_<SLICE_INDEX>(_<SUFFIX>)?
//
// This syntax is the only one that is able to manage smoothly every existing type in Golang and it is a determinist syntax.
func (l *Lamenv) decodeSlice(v reflect.Value, parts []string) error {
	sliceType := v.Type().Elem()
	// While we are able to find an environment variable that is starting by <PREFIX>_<SLICE_INDEX>
	// then it will create a new item in a slice and will use the next recursive loop to set it.
	i := 0
	for ok := contains(append(parts, strconv.Itoa(i))); ok; ok = contains(append(parts, strconv.Itoa(i))) {
		if stop, err := l.stopRecursion(sliceType, append(parts, strconv.Itoa(i))); stop || err != nil {
			// The element has a self-referencing type, and its prefix is decoded through another field
			// or no environment variable can be read into it. Like a missing index, it ends the slice.
			return err
		}
		var sliceElem reflect.Value
		if i < v.Len() {
			// that means there is already an element in the slice and should just complete or override the value
			sliceElem = v.Index(i)
		} else {
			// in that case we have to create a new element
			sliceElem = reflect.Indirect(reflect.New(sliceType))
		}
		if err := l.decode(sliceElem, append(parts, strconv.Itoa(i))); err != nil {
			return err
		}

		if i >= v.Len() {
			// in case we have created a new element, then we need to add it to the slice
			v.Set(reflect.Append(v, sliceElem))
		}
		i++
	}
	return nil
}

// asNewObject calls f, a method of a type implementing Unmarshaler or encoding.TextUnmarshaler.
// If f calls the method Unmarshal of the same Lamenv, that call decodes a new object:
// it doesn't see the struct types being decoded by the current call, which are restored afterwards.
func (l *Lamenv) asNewObject(f func() error) error {
	decoding, fields := l.decoding, l.fields
	l.decoding, l.fields = nil, nil
	unread := l.unread()
	defer func() {
		l.decoding, l.fields = decoding, fields
		// the variables read by a call of Unmarshal made by f don't count as read by the call in progress.
		l.nestedReads += unread - l.unread()
	}()
	return f()
}

// unread returns the number of environment variables not read yet by the call in progress:
// the variables read by a call of Unmarshal made by a type implementing Unmarshaler or encoding.TextUnmarshaler
// count as not read, like the variables such a type reads with os.Getenv.
func (l *Lamenv) unread() int {
	return len(l.env) + l.nestedReads
}

// textUnmarshaler returns the value of ptr as an encoding.TextUnmarshaler whose method UnmarshalText
// is called through the method asNewObject, if ptr implements encoding.TextUnmarshaler.
func (l *Lamenv) textUnmarshaler(ptr reflect.Value) (encoding.TextUnmarshaler, bool) {
	p, ok := ptr.Interface().(encoding.TextUnmarshaler)
	if !ok {
		return nil, false
	}
	return textUnmarshalerCall{l: l, p: p}, true
}

// textUnmarshalerCall calls the method UnmarshalText of p through the method asNewObject of l.
type textUnmarshalerCall struct {
	l *Lamenv
	p encoding.TextUnmarshaler
}

func (c textUnmarshalerCall) UnmarshalText(text []byte) error {
	return c.l.asNewObject(func() error { return c.p.UnmarshalText(text) })
}

// structDecoding describes a struct type being decoded.
type structDecoding struct {
	// depth is the number of parts used to decode the innermost occurrence of the type.
	depth int
	// outermost is the number of Go fields leading to the outermost occurrence of the type.
	outermost int
	// decoded contains the prefixes decoded with a nested occurrence of the type,
	// since the outermost occurrence started to be decoded.
	decoded map[string]decodedPrefix
}

// decodedPrefix describes how a prefix was decoded with a nested occurrence of a struct type.
type decodedPrefix struct {
	// fields is the path of the Go fields leading to the prefix from the outermost occurrence of the type.
	fields string
	// hasRead is true when an environment variable not read before was read to decode the prefix.
	hasRead bool
}

// fieldPath returns the path of the Go fields leading to the value being decoded
// from the outermost occurrence of the struct type d, like "A.B", followed by the given inline fields, if any.
// The names of the Go fields tell apart the fields leading to the same prefix,
// like a field inlined into a struct having a field with the same name, or two fields with the same tag.
func (l *Lamenv) fieldPath(d *structDecoding, inlineFields ...string) string {
	// the full slice expression makes append copy the slice to add the inline fields, instead of writing into l.fields.
	return strings.Join(append(l.fields[d.outermost:len(l.fields):len(l.fields)], inlineFields...), ".")
}

// stopRecursion reports whether decoding a value of type t must be stopped,
// because t is a struct (or a pointer to a struct) already being decoded higher in the tree.
// It prevents an infinite recursion on a self-referencing type, like a linked list or a tree.
// Decoding such a type again is only useful when it consumes at least one more part (i.e. it is not inlined into itself)
// and when an environment variable can be read into it: a variable starting with the given parts followed by an underscore,
// or the variable named after the parts when an inline field reads it (see the method readsOwnVariable).
//
// Several fields can lead to the same parts, like the fields "a.a" and "a_a" both leading to A_A,
// or two Go fields with the same name. They are told apart by the path of their Go fields.
// The parts are only decoded through the first one, otherwise the number of decodings could grow exponentially.
// It returns an error if an environment variable was read through the first one, since it can be read through the others.
func (l *Lamenv) stopRecursion(t reflect.Type, parts []string) (bool, error) {
	// like the method decode, the pointer itself is tested for the interfaces, and only one pointer is followed.
	ptr := t
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	} else {
		ptr = reflect.PointerTo(t)
	}
	d, ok := l.decoding[t]
	if !ok {
		return false, nil
	}
	if ptr.Implements(reflect.TypeOf((*Unmarshaler)(nil)).Elem()) ||
		ptr.Implements(reflect.TypeOf((*encoding.TextUnmarshaler)(nil)).Elem()) {
		// the method decode calls the method of the interface, without decoding the fields, so it can't recurse.
		// The struct type is being decoded field by field because it was reached through a named pointer type,
		// which has no method.
		return false, nil
	}
	if len(parts) <= d.depth {
		return true, nil
	}
	if !containsPrefix(parts) {
		// a struct reads the environment variables starting with its prefix followed by an underscore,
		// and only reads the variable named after its prefix through an inline field.
		if _, _, exist := lookupEnv(parts); !exist || !l.readsOwnVariable(t, parts, nil, nil) {
			return true, nil
		}
	}
	return l.decodedThroughAnotherField(d, t, buildEnvVariable(parts), nil)
}

// decodedThroughAnotherField reports whether the prefix was decoded with a nested occurrence of the struct type t,
// described by d, through another field than the one being decoded, followed by the given inline fields, if any.
// The prefix is only decoded through the first field leading to it (see the method stopRecursion).
// It returns an error if an environment variable was read through the first one, since it can be read through the others.
func (l *Lamenv) decodedThroughAnotherField(d *structDecoding, t reflect.Type, prefix string, inlineFields []string) (bool, error) {
	previous, ok := d.decoded[prefix]
	if !ok {
		return false, nil
	}
	fields := l.fieldPath(d, inlineFields...)
	if previous.fields == fields {
		// the same field is decoded again, like the value of a map key found by several environment variables.
		return false, nil
	}
	if previous.hasRead {
		return true, fmt.Errorf("the environment variables starting with %s can be read through several fields of %s: '%s' and '%s'", prefix, t, previous.fields, fields)
	}
	return true, nil
}

// readsOwnVariable returns true if a value of the struct type t reads the environment variable named after its parts.
// It reads it through its inline (or squash) fields, which the method decodeStruct decodes with the same parts:
// a field implementing Unmarshaler or encoding.TextUnmarshaler, a field holding a value decoded by the method decodeNative,
// or a struct reading this variable through its own inline fields.
// An inline struct that the method stopRecursion stops without error doesn't read it: its type is already being decoded
// with as many parts, or the parts were decoded through another field of its type without reading a variable.
// path contains the names of the inline fields leading to t from the value being decoded, which tell its field apart.
// seen contains the struct types already looked at, so that a struct inlined into itself is looked at once.
func (l *Lamenv) readsOwnVariable(t reflect.Type, parts []string, path []string, seen []reflect.Type) bool {
	if containsType(seen, t) {
		return false
	}
	// the full slice expression makes append copy the slice, which is shared with the caller.
	seen = append(seen[:len(seen):len(seen)], t)
	unmarshaler := reflect.TypeOf((*Unmarshaler)(nil)).Elem()
	textUnmarshaler := reflect.TypeOf((*encoding.TextUnmarshaler)(nil)).Elem()
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if len(field.PkgPath) > 0 {
			// like in the method decodeStruct, a field not exported is not decoded.
			continue
		}
		tags, ok := l.lookupTag(field.Tag)
		if !ok || tags[0] == "-" || (!containStr(tags[1:], squash) && !containStr(tags[1:], inline)) {
			continue
		}
		fieldType := field.Type
		// like the method decode, the pointer itself is tested for the interfaces, and only one pointer is followed.
		ptr := fieldType
		if fieldType.Kind() == reflect.Pointer {
			fieldType = fieldType.Elem()
		} else {
			ptr = reflect.PointerTo(fieldType)
		}
		if ptr.Implements(unmarshaler) || ptr.Implements(textUnmarshaler) {
			return true
		}
		switch fieldType.Kind() {
		case reflect.Struct:
			// the decoding reaches this field through the inline fields of path.
			inlineFields := append(path[:len(path):len(path)], field.Name)
			if d, ok := l.decoding[fieldType]; ok {
				if len(parts) <= d.depth {
					// the method stopRecursion stops this field: its type is already being decoded with these parts.
					continue
				}
				if stop, err := l.decodedThroughAnotherField(d, fieldType, buildEnvVariable(parts), inlineFields); stop && err == nil {
					// the method stopRecursion stops it too: the parts were decoded through another field of its type,
					// without reading a variable. With an error, the decoding goes on to return it.
					continue
				}
			}
			if l.readsOwnVariable(fieldType, parts, inlineFields, seen) {
				return true
			}
		case reflect.String, reflect.Bool,
			reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
			reflect.Float32, reflect.Float64:
			return true
		}
	}
	return false
}

// enterStruct records that the struct type t is being decoded with the given parts.
// It adds an element to l.fields for the Go field of the struct being decoded, which the method decodeStruct sets.
// It returns the function to call once the struct is decoded.
func (l *Lamenv) enterStruct(t reflect.Type, parts []string) func() {
	d, ok := l.decoding[t]
	if !ok {
		if l.decoding == nil {
			l.decoding = make(map[reflect.Type]*structDecoding)
		}
		l.decoding[t] = &structDecoding{depth: len(parts), outermost: len(l.fields)}
		l.fields = append(l.fields, "")
		return func() {
			l.fields = l.fields[:len(l.fields)-1]
			delete(l.decoding, t)
		}
	}
	previousDepth := d.depth
	d.depth = len(parts)
	unread := l.unread()
	fields := l.fieldPath(d)
	l.fields = append(l.fields, "")
	return func() {
		l.fields = l.fields[:len(l.fields)-1]
		d.depth = previousDepth
		prefix := buildEnvVariable(parts)
		if _, ok := d.decoded[prefix]; ok {
			// the prefix was decoded again through the same field: the first decoding describes it.
			return
		}
		if d.decoded == nil {
			d.decoded = make(map[string]decodedPrefix)
		}
		d.decoded[prefix] = decodedPrefix{fields: fields, hasRead: l.unread() < unread}
	}
}

func (l *Lamenv) decodeStruct(v reflect.Value, parts []string) error {
	defer l.enterStruct(v.Type(), parts)()
	for i := 0; i < v.NumField(); i++ {
		field := v.Field(i)
		fieldType := v.Type().Field(i)
		if len(fieldType.PkgPath) > 0 {
			// the field is not exported, so no need to look at it as we won't be able to set it in a later stage
			continue
		}
		l.fields[len(l.fields)-1] = fieldType.Name
		var fieldName string
		tags, ok := l.lookupTag(fieldType.Tag)
		if ok {
			fieldName = tags[0]
			tags = tags[1:]
			if fieldName == "-" {
				continue
			}
			if containStr(tags, squash) || containStr(tags, inline) {
				if err := l.decode(field, parts); err != nil {
					return err
				}
				continue
			}
			if containStr(tags, omitempty) {
				// Here we only have to check if there is one environment variable that is starting by the current parts
				// It's not necessary accurate if you have one field that is a prefix of another field.
				// But it's not really a big deal since it will just loop another time for nothing and could eventually initialize the field. But this case will not occur so often.
				// To be more accurate, we would have to check the type of the field, because if it's a native type, then we will have to check if the parts are matching an environment variable.
				// If it's a struct or an array or a map, then we will have to check if there is at least one variable starting by the parts + "_" (which would remove the possibility of having a field being a prefix of another one)
				// So it's simpler like that. Let's see if I'm wrong or not.
				if !contains(append(parts, fieldName)) {
					continue
				}
			}
		} else {
			fieldName = fieldType.Name
		}
		if err := l.decode(field, append(parts, fieldName)); err != nil {
			return err
		}
	}
	return nil
}

func (l *Lamenv) decodeMap(v reflect.Value, parts []string) error {
	keyType := v.Type().Key()
	valueType := v.Type().Elem()
	if keyType.Kind() != reflect.String {
		return fmt.Errorf("unable to unmarshal a map with a key that is not a string")
	}
	if valueType.Kind() == reflect.Map {
		return fmt.Errorf("unable to unmarshal a map of a map, it's not a determinist datamodel")
	}
	valMap := v
	if v.IsNil() {
		mapType := reflect.MapOf(keyType, valueType)
		valMap = reflect.MakeMap(mapType)
	}
	// The main issue with the map when you are dealing with environment variable is to be able to find the key of the map
	// A way to achieve it is to take a look at the type of the value of the map.
	// It will be used to find every potential future parts, which will be then used as a variable suffix.
	// Like that we are able catch the key that would be in the middle of the prefix parts and the future parts

	// Let's create first the struct that would represent what is behind the value of the map
	parser := newRing(valueType, l.tagSupports)

	// then foreach environment variable:
	// 1. Remove the prefix parts
	// 2. Pass the remaining parts to the parser that would return the prefix to be used.
	for e := range l.env {
		variable := buildEnvVariable(parts)
		trimEnv := strings.TrimPrefix(e, variable+"_")
		if trimEnv == e {
			// TrimPrefix didn't remove anything, so that means, the environment variable doesn't start with the prefix parts
			continue
		}
		futureParts := strings.Split(trimEnv, "_")
		prefix, err := guessPrefix(futureParts, parser)
		if err != nil {
			return err
		}
		if len(prefix) == 0 {
			// no prefix find, let's move to the next environment
			continue
		}
		keyString := strings.ToLower(prefix)
		value := reflect.Indirect(reflect.New(valueType))
		if err := l.decode(value, append(parts, keyString)); err != nil {
			return err
		}
		key := reflect.Indirect(reflect.New(reflect.TypeOf("")))
		key.SetString(strings.TrimSpace(strings.ToLower(keyString)))
		valMap.SetMapIndex(key, value)
	}
	// Set the built up map to the value
	v.Set(valMap)
	return nil
}
