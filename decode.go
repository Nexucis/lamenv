package lamenv

import (
	"encoding"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	omitempty = "omitempty"
	squash    = "squash"
	inline    = "inline"
)

var durationType = reflect.TypeFor[time.Duration]()

func (l *Lamenv) decode(conf reflect.Value, parts []string) error {
	// stopRecursion also stops a chain of pointers coming back to a type already in it, like "type P *P",
	// whose pointers the loop below would allocate forever.
	if stop, err := l.stopRecursion(conf.Type(), parts); stop || err != nil {
		return err
	}
	v := conf
	// ptr will be used to try if the value is implementing the interface Unmarshaler.
	// if it's the case then, the implementation of the interface has the priority.
	// Every pointer of a chain is followed, like a ***int: ptr is the last one, and v the value it points to.
	var ptr reflect.Value
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			// if the pointer is not initialized, then accessing to its element will return `reflect.invalid`
			// So we have to create a new instance of the pointer first
			v.Set(reflect.New(v.Type().Elem()))
		}
		ptr = v
		v = v.Elem()
	}
	if !ptr.IsValid() {
		// the value isn't a pointer, so the interfaces are tested on a pointer to a copy of it.
		ptr = reflect.New(v.Type())
		ptr.Elem().Set(v)
	}

	if p, ok := reflect.TypeAssert[Unmarshaler](ptr); ok {
		// The method gets a copy, because it may keep the parts or change them, while the library appends to the
		// same slice for the next fields. slices.Clone keeps a nil slice nil and an empty one empty.
		if err := l.asNewObject(func() error { return p.UnmarshalEnv(slices.Clone(parts)) }); err != nil {
			return err
		}
		// in case the method UnmarshalEnv() is setting some parameter in the struct, we have to save these changes
		v.Set(ptr.Elem())
		return nil
	}

	if p, ok := l.textUnmarshaler(ptr); ok {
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

	switch k := v.Kind(); {
	case k == reflect.Map:
		if err := l.decodeMap(v, parts); err != nil {
			return err
		}
	case k == reflect.Slice, k == reflect.Array:
		if err := l.decodeSlice(v, parts); err != nil {
			return err
		}
	case k == reflect.Struct:
		if err := l.decodeStruct(v, parts); err != nil {
			return err
		}
	case isNativeKind(k):
		if variable, input, exist := lookupEnv(parts); exist {
			l.consume(variable)
			return l.decodeNative(v, input)
		}
	}
	// The method decodeNative doesn't decode the other kinds, like an interface or a complex.
	// So the variable named after the parts is not read: it can then be read to decode another key of a map.
	return nil
}

// pointedType follows the chain of pointers starting at t, the way the method decode does: every pointer is followed,
// like a ***int. It is the one place that walks a chain of pointer types, so that the parser and the decode helpers
// end it where decode does.
// elem is the first type of the chain that isn't a pointer. last is the last pointer type of the chain, the one decode
// tests for the interfaces Unmarshaler and encoding.TextUnmarshaler, or reflect.PointerTo(t) when t isn't a pointer.
// ok is false when the chain comes back to a type already in it, like "type P *P" or "type A *B; type B *A":
// it never ends with a value, so nothing is read into it.
func pointedType(t reflect.Type) (elem reflect.Type, last reflect.Type, ok bool) {
	if t.Kind() != reflect.Pointer {
		return t, reflect.PointerTo(t), true
	}
	var chain []reflect.Type
	for t.Kind() == reflect.Pointer {
		if slices.Contains(chain, t) {
			return nil, nil, false
		}
		chain = append(chain, t)
		t = t.Elem()
	}
	return t, chain[len(chain)-1], true
}

// isNativeKind returns true for the kinds that the method decodeNative reads from one environment variable:
// a string, a bool, an integer (except a uintptr) and a float.
func isNativeKind(k reflect.Kind) bool {
	switch k {
	case reflect.String, reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return true
	}
	return false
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
// An array is decoded the same way, up to its length: the variables of the indexes past it are ignored.
func (l *Lamenv) decodeSlice(v reflect.Value, parts []string) error {
	sliceType := v.Type().Elem()
	// While we are able to find an environment variable that is starting by <PREFIX>_<SLICE_INDEX>
	// then it will create a new item in a slice and will use the next recursive loop to set it.
	i := 0
	isArray := v.Kind() == reflect.Array
	// An array stops at its length, without looking for the variables past it.
	hasNext := func() bool {
		return (!isArray || i < v.Len()) && contains(append(parts, strconv.Itoa(i)))
	}
	for ok := hasNext(); ok; ok = hasNext() {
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
	p, ok := reflect.TypeAssert[encoding.TextUnmarshaler](ptr)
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
// because t is a struct (or a chain of pointers to a struct) already being decoded higher in the tree,
// or a chain of pointers coming back to a type already in it, like "type P *P", into which nothing can be read.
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
	// like the method decode, every pointer is followed, and the last one is tested for the interfaces.
	t, ptr, ok := pointedType(t)
	if !ok {
		// the chain never ends with a value: nothing is read into it, and none of its pointers is allocated.
		return true, nil
	}
	d, ok := l.decoding[t]
	if !ok {
		return false, nil
	}
	if ptr.Implements(unmarshalerType) || ptr.Implements(textUnmarshalerType) {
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
	if slices.Contains(seen, t) {
		return false
	}
	// slices.Clip makes append copy the slice, which is shared with the caller.
	seen = append(slices.Clip(seen), t)
	for field := range t.Fields() {
		if len(field.PkgPath) > 0 {
			// like in the method decodeStruct, a field not exported is not decoded.
			continue
		}
		if tag := l.fieldTag(field); tag.ignored || !tag.inline {
			continue
		}
		// like the method decode, every pointer is followed, and the last one is tested for the interfaces.
		fieldType, ptr, ok := pointedType(field.Type)
		if !ok {
			// the method stopRecursion stops a chain of pointers coming back to a type already in it.
			continue
		}
		if ptr.Implements(unmarshalerType) || ptr.Implements(textUnmarshalerType) {
			return true
		}
		switch k := fieldType.Kind(); {
		case k == reflect.Struct:
			// the decoding reaches this field through the inline fields of path.
			// slices.Clip is the full slice expression: it makes append copy the slice, which is shared with the caller.
			inlineFields := append(slices.Clip(path), field.Name)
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
		case isNativeKind(k):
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
	for i := range v.NumField() {
		field := v.Field(i)
		fieldType := v.Type().Field(i)
		if len(fieldType.PkgPath) > 0 {
			// the field is not exported, so no need to look at it as we won't be able to set it in a later stage
			continue
		}
		l.fields[len(l.fields)-1] = fieldType.Name
		tag := l.fieldTag(fieldType)
		if tag.ignored {
			continue
		}
		if tag.inline {
			if err := l.decode(field, parts); err != nil {
				return err
			}
			continue
		}
		if tag.omitempty && !l.hasVariable(fieldType.Type, append(parts, tag.name), nil) {
			// no environment variable can be decoded into the field, so it is left as it is.
			continue
		}
		if err := l.decode(field, append(parts, tag.name)); err != nil {
			return err
		}
	}
	return nil
}

var (
	unmarshalerType     = reflect.TypeFor[Unmarshaler]()
	textUnmarshalerType = reflect.TypeFor[encoding.TextUnmarshaler]()
)

// hasVariable returns false when no environment variable can be decoded into a value of the type t
// named after the parts. It follows the way the method decode reads each type:
//   - a string, a bool, an integer or a float, except a uintptr, or a type implementing encoding.TextUnmarshaler,
//     reads the variable named after the parts;
//   - a slice reads its elements from the index 0, and stops at the first missing one, an array also at its length;
//   - a type implementing Unmarshaler can read the variable named after the parts,
//     or the ones starting with them followed by an underscore;
//   - a struct or a map reads the variables starting with the parts followed by an underscore;
//   - a struct also reads what its inline (or squash) fields read, since they are decoded with the same parts;
//   - nothing is decoded into the other kinds, like an interface or a complex.
//
// For a struct or a map, the variable of another field can start with the parts, like PROXY_MODE for the field PROXY.
// hasVariable then returns true, while nothing is decoded into the value.
// Like in the method decode, every pointer of a chain is followed: the last one is tested for the interfaces,
// then the chain is considered like the type it ends with. A named pointer type has no method, even when the type
// it points to has some. Nothing is decoded into a chain of pointers coming back to a type already in it,
// like "type P *P".
// checked contains the struct types whose inline fields are already checked, so that a struct inlined into itself
// is checked once. It can be nil.
func (l *Lamenv) hasVariable(t reflect.Type, parts []string, checked map[reflect.Type]bool) bool {
	t, ptr, ok := pointedType(t)
	if !ok {
		return false
	}
	// the interfaces come first, like in the method decode.
	switch {
	case ptr.Implements(unmarshalerType):
		return contains(parts)
	case ptr.Implements(textUnmarshalerType):
		_, _, exist := lookupEnv(parts)
		return exist
	}
	switch k := t.Kind(); {
	case k == reflect.Slice, k == reflect.Array:
		// nothing is decoded into a zero-length array.
		return (k == reflect.Slice || t.Len() > 0) && contains(append(parts, "0"))
	case k == reflect.Map:
		return containsPrefix(parts)
	case k == reflect.Struct:
		return containsPrefix(parts) || l.inlineHasVariable(t, parts, checked)
	case isNativeKind(k):
		_, _, exist := lookupEnv(parts)
		return exist
	}
	// The method decodeNative decodes no other kind, like an interface or a complex.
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
	for field := range t.Fields() {
		if len(field.PkgPath) > 0 {
			// like in the method decodeStruct, a field not exported is not decoded.
			continue
		}
		if tag := l.fieldTag(field); tag.ignored || !tag.inline {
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
		return errors.New("unable to unmarshal a map with a key that is not a string")
	}
	if valueType.Kind() == reflect.Map {
		return errors.New("unable to unmarshal a map of a map, it's not a determinist datamodel")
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
	slices.Sort(variables)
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
	slices.Sort(keys)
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
