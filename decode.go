package lamenv

import (
	"encoding"
	"fmt"
	"reflect"
	"sort"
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
		if err := p.UnmarshalEnv(parts); err != nil {
			return err
		}
		// in case the method UnmarshalEnv() is setting some parameter in the struct, we have to save these changes
		v.Set(ptr.Elem())
		return nil
	}

	if p, ok := ptr.Interface().(encoding.TextUnmarshaler); ok {
		if variable, input, exist := lookupEnv(parts); exist {
			l.consume(variable)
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
	case reflect.String, reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		if variable, input, exist := lookupEnv(parts); exist {
			l.consume(variable)
			return l.decodeNative(v, input)
		}
	}
	// The method decodeNative doesn't decode the other kinds, like an interface, an array, or a pointer pointed to
	// by another one, since only one pointer is followed. So the variable named after the parts is not read:
	// it can then be read to decode another key of a map.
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
		s := strings.TrimSpace(input)
		// Parsing with 64 bits returns a syntax error for a value that isn't a number,
		// even when its first digits are out of the range of the field, which parsing with the size of the field doesn't.
		// It still returns a range error when the first digits don't fit in a uint64: strconv.ParseInt reads the digits
		// as a uint64, and stops at the one overflowing it.
		i, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return err
		}
		if v.OverflowInt(i) {
			// a number that doesn't fit in the field returns an error, instead of being silently truncated.
			return &strconv.NumError{Func: "ParseInt", Num: s, Err: strconv.ErrRange}
		}
		v.SetInt(i)
	}

	return nil
}

func (l *Lamenv) decodeUInt(v reflect.Value, input string) error {
	s := strings.TrimSpace(input)
	// like in the method decodeInt, parsing with 64 bits returns a syntax error for a value that isn't a number,
	// unless its first digits don't fit in a uint64.
	i, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		if isNegativeInteger(s) {
			// ParseUint returns a syntax error for a negative number, while it is a number out of the range of the field.
			return &strconv.NumError{Func: "ParseUint", Num: s, Err: strconv.ErrRange}
		}
		return err
	}
	if v.OverflowUint(i) {
		return &strconv.NumError{Func: "ParseUint", Num: s, Err: strconv.ErrRange}
	}
	v.SetUint(i)
	return nil
}

// isNegativeInteger returns true if s is a negative integer written in base 10, including one too small for an int64.
// It looks at every character: strconv.ParseInt reads the digits as a uint64, and returns a range error as soon as
// they overflow it, before reading the rest of the value, so it would take -99999999999999999999x for a number.
func isNegativeInteger(s string) bool {
	digits := strings.TrimPrefix(s, "-")
	if len(digits) == len(s) || digits == "" {
		return false
	}
	for _, c := range digits {
		if c < '0' || c > '9' {
			return false
		}
	}
	// like for strconv.ParseInt, -0 is zero, not a negative number.
	return strings.TrimLeft(digits, "0") != ""
}

func (l *Lamenv) decodeFloat(v reflect.Value, input string) error {
	i, err := strconv.ParseFloat(strings.TrimSpace(input), v.Type().Bits())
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

func (l *Lamenv) decodeStruct(v reflect.Value, parts []string) error {
	for i := 0; i < v.NumField(); i++ {
		field := v.Field(i)
		fieldType := v.Type().Field(i)
		if len(fieldType.PkgPath) > 0 {
			// the field is not exported, so no need to look at it as we won't be able to set it in a later stage
			continue
		}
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
			if containStr(tags, omitempty) && !l.hasVariable(fieldType.Type, append(parts, fieldName), nil) {
				// no environment variable can be decoded into the field, so it is left as it is.
				continue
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

var (
	unmarshalerType     = reflect.TypeOf((*Unmarshaler)(nil)).Elem()
	textUnmarshalerType = reflect.TypeOf((*encoding.TextUnmarshaler)(nil)).Elem()
)

// hasVariable returns false when no environment variable can be decoded into a value of the type t
// named after the parts. It follows the way the method decode reads each type:
//   - a string, a bool, an integer or a float, except a uintptr, or a type implementing encoding.TextUnmarshaler,
//     reads the variable named after the parts;
//   - a slice reads its elements from the index 0, and stops at the first missing one;
//   - a type implementing Unmarshaler can read the variable named after the parts,
//     or the ones starting with them followed by an underscore;
//   - a struct or a map reads the variables starting with the parts followed by an underscore;
//   - a struct also reads what its inline (or squash) fields read, since they are decoded with the same parts;
//   - nothing is decoded into the other kinds, like an array, an interface or a complex.
//
// For a struct or a map, the variable of another field can start with the parts, like PROXY_MODE for the field PROXY.
// hasVariable then returns true, while nothing is decoded into the value.
// Like in the method decode, a pointer is tested for the interfaces, then considered like the type it points to:
// only one pointer is followed. A named pointer type has no method, even when the type it points to has some.
// checked contains the struct types whose inline fields are already checked, so that a struct inlined into itself
// is checked once. It can be nil.
func (l *Lamenv) hasVariable(t reflect.Type, parts []string, checked map[reflect.Type]bool) bool {
	ptr := t
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	} else {
		ptr = reflect.PointerTo(t)
	}
	// the interfaces come first, like in the method decode.
	switch {
	case ptr.Implements(unmarshalerType):
		return contains(parts)
	case ptr.Implements(textUnmarshalerType):
		_, _, exist := lookupEnv(parts)
		return exist
	}
	switch t.Kind() {
	case reflect.Slice:
		return contains(append(parts, "0"))
	case reflect.Map:
		return containsPrefix(parts)
	case reflect.Struct:
		return containsPrefix(parts) || l.inlineHasVariable(t, parts, checked)
	case reflect.String, reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		_, _, exist := lookupEnv(parts)
		return exist
	}
	// The method decodeNative decodes no other kind, like an interface, an array, a complex or a pointer to a pointer.
	return false
}

// inlineHasVariable returns true when an environment variable can be decoded into one of the inline (or squash) fields
// of the struct type t, which the method decodeStruct decodes with the parts of the struct.
func (l *Lamenv) inlineHasVariable(t reflect.Type, parts []string, checked map[reflect.Type]bool) bool {
	if checked[t] {
		return false
	}
	if checked == nil {
		checked = make(map[reflect.Type]bool)
	}
	checked[t] = true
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
		if l.hasVariable(field.Type, parts, checked) {
			return true
		}
	}
	return false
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

	// then foreach environment variable starting with the prefix parts:
	// 1. Remove the prefix parts
	// 2. Pass the remaining parts to the parser that would return the prefix to be used.
	// The variables are sorted, so the result doesn't depend on the random iteration order of the map l.env.
	variablePrefix := buildEnvVariable(parts) + "_"
	var variables []string
	for e := range l.env {
		if strings.HasPrefix(e, variablePrefix) {
			variables = append(variables, e)
		}
	}
	sort.Strings(variables)
	// unresolved contains the variables for which the parser failed (usually because several keys are possible),
	// associated to the error returned by the parser.
	type unresolvedVariable struct {
		name string
		err  error
	}
	var unresolved []unresolvedVariable
	// keyVariables contains the variables finding each key.
	keyVariables := make(map[string][]string)
	var keys []string
	for _, e := range variables {
		futureParts := strings.Split(strings.TrimPrefix(e, variablePrefix), "_")
		prefix, err := guessPrefix(futureParts, parser)
		if err != nil {
			// The variable can still be used to decode the key found with another variable.
			// So it's only an error if the variable remains unused once every other variable is decoded.
			unresolved = append(unresolved, unresolvedVariable{name: e, err: err})
			continue
		}
		if len(prefix) == 0 {
			// no prefix find, let's move to the next environment
			continue
		}
		keyString := strings.ToLower(prefix)
		if _, ok := keyVariables[keyString]; !ok {
			keys = append(keys, keyString)
		}
		keyVariables[keyString] = append(keyVariables[keyString], e)
	}
	// The keys are decoded in the order of their names, so a key is decoded before the ones whose name starts with it.
	sort.Strings(keys)
	// readBy contains the variables read to decode the keys, associated to the key reading them.
	readBy := make(map[string]string)
	for _, keyString := range keys {
		if ownedByDecodedKeys(keyVariables[keyString], readBy) {
			// Every variable finding the key has been read as a variable of a key decoded before. Like an ambiguous
			// variable, such a variable belongs to the key reading it, which happens when the parser and the decoder see
			// a field differently, like a struct implementing encoding.TextUnmarshaler: the parser sees its fields,
			// while the decoder reads the variable named after it.
			// A variable read by a key without being one of its variables, like the section of another key read by a type
			// implementing Unmarshaler with the same Lamenv, doesn't belong to it.
			continue
		}
		keyVariable := buildEnvVariable(append(parts, keyString))
		// The key has the type of the keys of the map, which can be a named type whose kind is string.
		key := reflect.Indirect(reflect.New(keyType))
		key.SetString(strings.TrimSpace(strings.ToLower(keyString)))
		value := reflect.Indirect(reflect.New(valueType))
		if existing := valMap.MapIndex(key); existing.IsValid() {
			// Like a struct field or an element of a slice, the value of a key already in the map is decoded in place:
			// the variables read update it, and what they don't set keeps its value, even when the key is found through
			// a variable that its value doesn't read.
			value.Set(existing)
		}
		read, err := l.decodeMapValue(value, append(parts, keyString))
		if err != nil {
			return err
		}
		// A variable read to decode several keys would end up in each of them, while it can only belong to one.
		for _, variable := range read {
			if variable != keyVariable && !strings.HasPrefix(variable, keyVariable+"_") {
				// It isn't a variable of the key, like a section shared by every key,
				// read by a type implementing Unmarshaler with the same Lamenv.
				continue
			}
			if other, ok := readBy[variable]; ok && other != keyString {
				// The keys are sorted, so the other key comes first.
				return fmt.Errorf("the variable %s is read by several keys: '%s', '%s'", variable, other, keyString)
			}
			readBy[variable] = keyString
		}
		valMap.SetMapIndex(key, value)
	}
	for _, u := range unresolved {
		if _, ok := l.env[u.name]; ok {
			// no key found through another variable consumed it (a type implementing Unmarshaler can still have read it).
			return fmt.Errorf("unable to choose the map key of the variable %s: %w", u.name, u.err)
		}
	}
	// Set the built up map to the value
	v.Set(valMap)
	return nil
}

// decodeMapValue decodes the value of a map key.
// It returns the environment variables read to decode it, in the order they were read.
func (l *Lamenv) decodeMapValue(value reflect.Value, parts []string) ([]string, error) {
	depth := len(l.keyReads)
	l.keyReads = append(l.keyReads, nil)
	defer func() {
		// Truncating the slice leaves the list in its backing array, so it's set to nil first:
		// a Lamenv kept to decode again doesn't keep it. The return statement has already read it.
		l.keyReads[depth] = nil
		l.keyReads = l.keyReads[:depth]
	}()
	err := l.decode(value, parts)
	return l.keyReads[depth], err
}

// ownedByDecodedKeys returns true if every environment variable was read as a variable of a key decoded before.
func ownedByDecodedKeys(variables []string, readBy map[string]string) bool {
	for _, variable := range variables {
		if _, ok := readBy[variable]; !ok {
			return false
		}
	}
	return true
}

// consume removes the environment variable from the ones left to decode,
// and records it as read by each map key being decoded.
func (l *Lamenv) consume(variable string) {
	delete(l.env, variable)
	for i := range l.keyReads {
		l.keyReads[i] = append(l.keyReads[i], variable)
	}
}
