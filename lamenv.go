// Package lamenv is proposing a way to support the environment variable for Golang.
// Using this package, you can encode or decode the environment variable with a proper Golang structure.
//
// Source code and other details for the project are available at GitHub:
//
//	https://github.com/Nexucis/lamenv
package lamenv

import (
	"os"
	"reflect"
	"slices"
	"strings"
)

var defaultTagSupported = []string{
	"yaml", "json", "mapstructure",
}

// The Unmarshaler interface may be implemented by types to customize their
// behavior when being unmarshaled from a series of environment variables.
//
// parts is the list of prefix that would composed the final environment variables.
// The method can keep parts: it gets a copy.
// Note: for the moment, customize the way to decode a type may not work when using a map.
// The main reason is because the system is then not able to determinate which key it has to use when unmarshalling a map.
//
// For an element of a slice or an array, or a field with the omitempty option that isn't inline (or squash),
// UnmarshalEnv is only called when an environment variable is named after the parts,
// or starts with them followed by an underscore. A variable only adding letters to their name,
// like APP_PASSWORDFILE for the parts APP and PASSWORD, isn't enough.
// In the other cases, like a field without the omitempty option, it's called whenever the decoding reaches the value.
// For example, when no variable is found for a struct with the omitempty option, its fields aren't decoded.
type Unmarshaler interface {
	UnmarshalEnv(parts []string) error
}

// The Marshaler interface may be implemented by types to customize their
// behavior when being marshaled into a series of environment variable document.
//
// parts is the list of prefix that would composed the final environment variables.
// The method can keep parts: it gets a copy.
//
// If an error is returned by MarshalEnv, the marshaling procedure stops
// and returns with the provided error.
type Marshaler interface {
	MarshalEnv(parts []string) error
}

// An InvalidUnmarshalError describes an invalid object passed to Unmarshal.
// The object must be a non-nil pointer or a non-nil map.
type InvalidUnmarshalError struct {
	// Type is the type of the object, nil when the object is nil.
	Type reflect.Type
}

func (e *InvalidUnmarshalError) Error() string {
	if e.Type == nil {
		return "lamenv: Unmarshal(nil)"
	}
	if e.Type.Kind() != reflect.Pointer && e.Type.Kind() != reflect.Map {
		return "lamenv: Unmarshal(non-pointer " + e.Type.String() + ")"
	}
	return "lamenv: Unmarshal(nil " + e.Type.String() + ")"
}

// An UnsupportedValueError is returned by Marshal when it's given a value it can't write,
// like a value that refers to itself.
type UnsupportedValueError struct {
	// Value is the value that can't be written.
	Value reflect.Value
	// Str describes why.
	Str string
}

func (e *UnsupportedValueError) Error() string {
	return "lamenv: unsupported value: " + e.Str
}

// Unmarshal is looking at the object to guess which environment variable is matching.
//
// Maps and pointers (to a struct, string, int, etc) are accepted as object.
// Every pointer of a chain is followed: a **int is read like an int, and each nil pointer of the chain is allocated.
// A nil pointer within a struct is initialized, even when no environment variable is decoded into it,
// except for a field with the omitempty option when no variable is found for it,
// and for a self-referencing type (see below).
// The object must be a non-nil pointer or a non-nil map, otherwise an *InvalidUnmarshalError is returned.
// A map passed by value is filled in place. When a method UnmarshalEnv or UnmarshalText of its type replaces the map,
// like *m = out, the map passed in is emptied (a NaN key too), then given the entries of the new map (none for a nil map),
// also when the method returns an error.
// The parts can be used to inject a prefix of the environment variable
//
// The elements of a slice are read from the variables named after their index, like APP_HOSTS_0 and APP_HOSTS_1,
// or starting with it followed by an underscore for a slice of struct, like APP_HOSTS_0_NAME.
// The indexes start at 0 and are written like Go writes an integer, without sign or leading zero:
// the decoding stops at the first missing index.
// An array is read the same way, and the variables of the indexes past its length are ignored.
//
// Struct fields are only unmarshalled if they are exported (have an
// upper case first letter), and are unmarshalled using the field name
// uppercased as the default key. Custom keys can be defined via the
// "json", "yaml" and "mapstructure" name in the field tag.
// The key is optional: a tag without a key, like `json:",omitempty"`, keeps the field name.
// The spaces around an option are ignored.
// If multiple tags are defined, they are considered in the order of the supported tags: by default "yaml" first,
// then "json", then "mapstructure", and then the ones added with AddTagSupport. OverrideTagSupport sets another list.
// Only the first of them found on the field is used, options included, even when it gives no key:
// with `yaml:",omitempty" json:"port"` the key is the name of the field.
// A field with the omitempty option is only decoded, and so a pointer only initialized,
// when an environment variable can be decoded into it: a variable named after a string, a bool,
// an integer (except a uintptr) or a float (or a value implementing encoding.TextUnmarshaler),
// a variable of the first element of a slice or an array (like APP_HOSTS_0, or APP_HOSTS_0_NAME for a slice
// or an array of struct),
// a variable starting with the name of a struct or a map followed by an underscore,
// or any of them for a value implementing Unmarshaler. The inline (or squash) fields of a struct
// are decoded with the name of the struct, so the variables they read count for the struct too.
// As the variable of another field can start with the name of a struct or a map,
// like APP_PROXY_MODE for the field proxy, such a field can be initialized with nothing in it.
// The omitempty option doesn't apply to an inline (or squash) field, which is always decoded.
//
// A number out of the range of its field, like 300 for an int8, -1 for a uint or 1e40 for a float32,
// returns an error wrapping strconv.ErrRange. It doesn't apply to a time.Duration, parsed by time.ParseDuration,
// which returns its own error, nor to the fields of type uintptr, complex64 and complex128, which are not decoded.
// A float is rounded to the nearest value of its field, as strconv.ParseFloat does: one too close to zero,
// like 1e-50 for a float32, becomes zero, and one just beyond the largest value, like 3.4028235e38 for a float32,
// becomes that value, without an error. Only a float that would be rounded to an infinity returns the range error.
//
// Note: When using a map, it's possible for the Unmarshal method to fail because it's finding multiple way to unmarshal
// the same environment variable for different field in the struct (that could be at different depth).
// It's usually because when using a map, the method has to guess which key to use to unmarshal the environment variable.
// And sometimes, it's possible there are several keys found.
// It doesn't fail when the ambiguous variable is read to unmarshal a key found through other environment variables.
// The keys are decoded in the order of their names, sorted like sort.Strings does, so a key is decoded before the keys
// whose names start with its name. A key found only through variables already read as the variables of another key
// (the ones named after that key, or starting with its name followed by an underscore) is not decoded:
// like an ambiguous variable, such a variable belongs to the key reading it.
// It fails if the same environment variable is read to unmarshal several keys, unless the key decoded after would
// read it through a map in its value: such a map only looks at the variables not read yet, so only the first key
// gets it.
// A type implementing Unmarshaler that reads the environment itself, with os.Getenv for example, reads variables
// that are not known: reading one of them to unmarshal several keys doesn't fail, and an ambiguous one fails even if
// a key reads it. The variables it reads with the method Unmarshal of the same Lamenv are known, like the others.
// Only the variables named after a key, or starting with its name followed by an underscore, count for this key,
// so a variable read for every key, like a section they share, doesn't fail. A map in such a section is only filled
// for the first key reading it, since a map only looks at the variables not read yet.
// The value of a key already in the map is decoded in place, like a struct field: the variables read update it,
// and what they don't set keeps its value.
//
// For a self-referencing type (like a linked list or a tree), a nested value of the same type
// is only decoded when an environment variable can be read into it: a variable starting with its prefix
// followed by an underscore, or the variable named after its prefix when an inline (or squash) field reads it,
// like a field implementing encoding.TextUnmarshaler. A value that isn't decoded is left as it is when it's a pointer
// (a nil pointer stays nil), ends the slice or the array like a missing index when it's an element of one, and is added
// with the zero value of its type when it's the value of a new map key.
// As the variable of another field can start with the prefix of the value, like APP_NEXT_HOP for the field next,
// such a value can be decoded with nothing in it.
// When several fields of such a type lead to the same prefix, like the fields "a.a" and "a_a" leading to A_A,
// the prefix is only decoded through the first one.
// If an environment variable is read through the first field, Unmarshal returns an error naming the Go fields,
// like 'A.A' and 'AA', since the variable can be read through the other fields too. This check has limits:
// no error is returned when the variable was already read through another field, when a type implementing Unmarshaler
// reads it, when a call of Unmarshal with the same Lamenv, made by a type implementing Unmarshaler or
// encoding.TextUnmarshaler, reads it, when a struct inlining the type reads it, or when a map comes after the field
// reading it, since a map only looks at the variables not read yet.
// These prefixes are only compared within one value of the type, including the values of the type nested in it:
// if the fields "a" and "a_a" of another struct both hold a value of the type,
// A_A is decoded through "a.a" and through "a_a", without error.
// A pointer type whose chain of pointers comes back to a type already in it, like "type P *P", never ends with a value:
// it is never decoded, so none of its pointers is allocated, and a map of it gets no key.
// This function decodes with a new Lamenv, created for each call. A type implementing Unmarshaler or
// encoding.TextUnmarshaler can call the method Unmarshal of the Lamenv decoding it, if it can reach it,
// like a Lamenv returned by New and kept in a package variable. The struct types being decoded by the call
// in progress don't stop that call: if it decodes its own type again, it has to stop by itself,
// like with encoding/json. That call goes on with the environment variables not read yet.
//
// Example of how to use it with the following environment variables available:
//
//	MY_PREFIX_A = 1
//	MY_PREFIX_B = 2
//
//	type T struct {
//		F int `json:"a,omitempty"`
//		B int
//	}
//	var t T
//	lamenv.Unmarshal(&t, []string{"MY_PREFIX"})
func Unmarshal(object any, parts []string) error {
	return New().Unmarshal(object, parts)
}

// Marshal serializes the value provided into a series of environment variables.
// The series of environment variables generated will reflect the structure of the value itself.
// Maps and pointers (to struct, string, int, etc) are accepted as the object parameter.
// A nil object or a nil pointer writes nothing.
// A float is written with the fewest digits that read back as the same value of its type (float32 or float64).
// It uses an exponent only when its absolute value is below 1e-6 or at least 1e21, like 0.5, 1000000 or 1e-07.
// An array is written like a slice: each element with its index, like APP_HOSTS_0,
// or APP_HOSTS_0_NAME for an array of struct.
// Every pointer of a chain is followed, like Unmarshal does: a **int writes the int it ends with,
// and a nil pointer on the way writes nothing.
// The omitempty option only checks the first pointer: a **T pointing to a non-nil *T is written even when the value
// it ends with is zero.
// Nothing is written for the kinds Unmarshal doesn't read: a complex, a chan, a func, an interface, a uintptr
// or an unsafe pointer. Marshal returns no error for them.
// A value that refers to itself, through a pointer, a map or a slice, returns an *UnsupportedValueError.
// A value reached twice by two paths, like a pointer held by two fields, is written twice.
// The variables written before an error, a cycle included, stay set.
//
// Marshal sets the variables in the environment of the current process, with os.Setenv, until they are unset.
// The processes started afterwards inherit them, unless they are given another environment.
// On Linux, other processes of the same user can read them in the /proc/<pid>/environ of these processes.
// The file of the current process only shows the environment it started with.
// Keep it in mind before marshaling a password.
//
// Struct fields are only marshalled if they are exported (have an upper case
// first letter), and are marshalled using the field name uppercased as the
// default key. Custom keys may be defined via the "json", "yaml" or "mapstructure" (by default) name in the field
// tag: the content preceding the first comma is used as the key, and the
// following comma-separated options are used to tweak the marshalling process.
//
// The field tag format accepted is:
//
//	`(...) json|yaml|mapstructure:"[<key>][,<flag1>[,<flag2>]]" (...)`
//
// The key is optional and defaults to the name of the field.
// The spaces around an option are ignored.
// If multiple tags are defined, they are considered in the order of the supported tags: by default "yaml" first,
// then "json", then "mapstructure", and then the ones added with AddTagSupport. OverrideTagSupport sets another list.
// Only the first of them found on the field is used, options included, even when it gives no key:
// with `yaml:",omitempty" json:"port"` the key is the name of the field.
//
// The following flags are currently supported:
//
//	omitempty              Only include the field if it's not set to the zero
//	                       value for the type or to empty slices or maps.
//	                       A nil pointer, or an interface holding one, is omitted.
//	                       Otherwise, when the type of the field, or a pointer to
//	                       it, has a method IsZero, the field is omitted if IsZero
//	                       returns true and kept otherwise, like a time.Time.
//	                       An IsZero promoted from an embedded field decides for
//	                       the whole struct, as with encoding/json's omitzero and
//	                       yaml.v3.
//	                       A struct or an array written with MarshalEnv or
//	                       MarshalText, like a netip.Addr, is omitted if it's the
//	                       zero value, its unexported fields included. Another
//	                       struct is omitted if all its exported fields are zero,
//	                       and another array if all its elements are zero.
//	                       If IsZero panics, like when it's promoted through an
//	                       embedded nil pointer, the field is checked as if it had
//	                       no IsZero, except that a struct or an array written with
//	                       MarshalEnv or MarshalText is then checked like another
//	                       struct or array.
//
//	inline or squash       Inline the field, which must be a struct,
//	                       causing all of its fields or keys to be processed as if
//	                       they were part of the outer struct.
//
// In addition, if the key is "-", the field is ignored.
//
// parts is the list of prefix of the future environment variable. It can be empty.
func Marshal(object any, parts []string) error {
	return New().Marshal(object, parts)
}

// Lamenv is the exported struct of the package that can be used to fine-tune the way to unmarshall the different struct.
// A Lamenv can be used for several calls, one after the other, but not by several goroutines at the same time,
// since the method Unmarshal keeps the state of the call in progress in it.
// The function Unmarshal of the package uses a new Lamenv for each call, so several goroutines can call it.
// A copy of a Lamenv is another Lamenv with the same configuration, even when it's made during a call:
// its calls don't go on with the calls of the Lamenv it was copied from.
type Lamenv struct {
	// call is the call of the method Unmarshal in progress, nil between calls.
	// A copy made during a call gets the state of that call, but isn't its owner.
	call *unmarshalCall
	// tagSupports is a list of tag like "yaml", "json"
	// that the code will look at it to know the name of the field
	tagSupports []string
	// keyReads contains, for each map key being decoded, the environment variables read to decode its value.
	// When a map is in the value of another map, the keys of the inner map come after the key of the outer map.
	keyReads [][]string
	// env is the map that is representing the list of the environment variable visited
	// The key is the name of the variable.
	// The value is not important, since once the variable would be used, then the key will be removed
	// It will be useful when a map is involved in order to not parse every possible variable
	// but only the one that are still not used.
	// The outermost call of the method Unmarshal builds it when it starts, from the environment variables set
	// at that time, and drops it when it ends. A call made during it, by a type implementing Unmarshaler
	// or encoding.TextUnmarshaler, uses the same one.
	env map[string]bool
	// decoding contains the struct types currently being decoded.
	// It is used to stop the recursion on a self-referencing type, like a linked list or a tree.
	decoding map[reflect.Type]*structDecoding
	// fields contains the names of the Go fields being decoded, one for each struct being decoded,
	// from the object passed to Unmarshal.
	fields []string
	// nestedReads is the number of environment variables read by the calls of Unmarshal made by a type
	// implementing Unmarshaler or encoding.TextUnmarshaler. Only its changes during a call matter.
	nestedReads int
}

// New is the method to use to initialize the struct Lamenv.
// The struct can then be fine tuned using the appropriate exported method.
func New() *Lamenv {
	return &Lamenv{
		tagSupports: slices.Clone(defaultTagSupported),
	}
}

// Unmarshal reads the object to guess and find the appropriate environment variable to use for the decoding.
// Once the environment variable matching the field looked is found, it will unmarshall the value and the set the field with it.
// Each call starts with every environment variable set at that time as not read, whatever an earlier call read.
// A call made during the decoding, by a type implementing Unmarshaler or encoding.TextUnmarshaler with the same
// Lamenv, goes on with the call in progress: the variables read before it, or by it, are not read again by a map.
// A copy of the Lamenv isn't the same Lamenv, even when it's made during the call: its calls start like the calls
// of a new one.
// The parts slice is only read: its array is never written, whatever its capacity.
func (l *Lamenv) Unmarshal(object any, parts []string) error {
	// Clipped, so appending a field name can't write into the array of the caller's parts.
	parts = slices.Clip(parts)
	// The object is checked before a call starts, so an invalid object returns without reading the environment.
	rv := reflect.ValueOf(object)
	if !rv.IsValid() || (rv.Kind() != reflect.Pointer && rv.Kind() != reflect.Map) || rv.IsNil() {
		return &InvalidUnmarshalError{Type: reflect.TypeOf(object)}
	}
	var byValue reflect.Value
	if rv.Kind() == reflect.Map {
		// A map passed by value can't be set, so it's decoded through a new pointer to it. That pointer holds the same
		// map, filled in place, unless a method UnmarshalEnv or UnmarshalText of its type replaces the map: the map
		// passed in then gets the entries of the new one, once the decoding ends.
		byValue = rv
		ptr := reflect.New(rv.Type())
		ptr.Elem().Set(rv)
		rv = ptr
	}
	if l.call == nil || l.call.owner != l {
		// No call of this Lamenv is in progress: the call owns the state of the decoding. It starts with every
		// environment variable as not read, whatever an earlier call read, and drops the list of these variables
		// when it ends, even on a panic. A call made during the decoding goes on with the variables not read yet.
		// The state starts empty, and only the configuration is kept, so a copy made during a call of another Lamenv
		// doesn't go on with that call. A new configuration field has to be kept here.
		call := &unmarshalCall{owner: l}
		*l = Lamenv{tagSupports: l.tagSupports, call: call, env: environ()}
		defer func() {
			call.owner = nil
			l.call, l.env = nil, nil
		}()
	}
	err := l.decode(rv, parts)
	if byValue.IsValid() {
		// Also on an error, as a pointer to the map would show the new map.
		replaceEntries(byValue, rv.Elem())
	}
	return err
}

// replaceEntries empties the map m, then gives it the entries of the map from, unless they are the same map.
// A nil from leaves m empty.
func replaceEntries(m, from reflect.Value) {
	if m.Pointer() == from.Pointer() {
		return
	}
	// Clear, since a key that isn't equal to itself, like a NaN, can't be deleted one by one.
	m.Clear()
	iter := from.MapRange()
	for iter.Next() {
		m.SetMapIndex(iter.Key(), iter.Value())
	}
}

// unmarshalCall is a call of the method Unmarshal, kept by the copies of the Lamenv made during the call.
type unmarshalCall struct {
	// owner is the Lamenv making the call, nil once the call has ended. So a copy made during the call doesn't keep
	// that Lamenv once the call has ended, and the copy, put back into it, doesn't go on with the call.
	owner *Lamenv
}

// environ returns the names of the environment variables.
func environ() map[string]bool {
	env := make(map[string]bool)
	for _, e := range os.Environ() {
		key, _, ok := strings.Cut(e, "=")
		if !ok {
			continue
		}
		env[key] = true
	}
	return env
}

// Marshal writes the object as environment variables. A nil object or a nil pointer writes nothing.
// It works like the function Marshal, with the tags supported by l:
// see [Marshal] for what is written and who can read the variables.
// The parts slice is only read: its array is never written, whatever its capacity.
func (l *Lamenv) Marshal(object any, parts []string) error {
	// Clipped, so appending a field name can't write into the array of the caller's parts.
	parts = slices.Clip(parts)
	if object == nil {
		return nil
	}
	return l.encode(reflect.ValueOf(object), parts, map[cycleKey]struct{}{})
}

// AddTagSupport modify the current tag list supported by adding the one passed as a parameter.
// If you prefer to override the default tag list supported by Lamenv, use the method OverrideTagSupport instead.
// A copy of the Lamenv, like c := *l, keeps its own list of tags: adding tags to one of them doesn't change the other.
func (l *Lamenv) AddTagSupport(tags ...string) *Lamenv {
	// Clipped, so a copy of l can't share the spare capacity of its tags.
	l.tagSupports = append(slices.Clip(l.tagSupports), tags...)
	return l
}

// OverrideTagSupport overrides the current tag list supported by the one passed as a parameter.
// If you prefer to add new tag supported instead of overriding the current list, use the method AddTagSupport instead.
// The tags are copied: the caller's slice is neither kept nor written.
func (l *Lamenv) OverrideTagSupport(tags ...string) *Lamenv {
	// Cloned, so a later AddTagSupport can't write into the caller's array.
	l.tagSupports = slices.Clone(tags)
	return l
}

// fieldTag is parseFieldTag with the tags supported by l.
func (l *Lamenv) fieldTag(field reflect.StructField) fieldTag {
	return parseFieldTag(field, l.tagSupports)
}

// contains returns true if at least one environment variable is named after the parts,
// or starts with the parts followed by an underscore.
func contains(parts []string) bool {
	if _, _, exist := lookupEnv(parts); exist {
		return true
	}
	return containsPrefix(parts)
}

// lookupEnv is returning:
// 1. the name of the environment variable
// 2. the value of the environment variable
// 3. if the environment variable exists
func lookupEnv(parts []string) (string, string, bool) {
	variable := buildEnvVariable(parts)
	value, ok := os.LookupEnv(variable)
	return variable, value, ok
}

// fieldTag is what the first supported tag of a struct field says about the field.
type fieldTag struct {
	name      string // the key given by the tag, or the name of the Go field when the tag gives none
	ignored   bool   // the key is "-"
	inline    bool   // the option inline or squash
	omitempty bool   // the option omitempty
}

// parseFieldTag reads the first tag of tagSupports found on the field.
// The key is the part before the first comma, and the options are the parts after it:
// inline, squash and omitempty are only options there, never the key.
// The spaces around an option are ignored, whereas the key is used as it is.
func parseFieldTag(field reflect.StructField, tagSupports []string) fieldTag {
	result := fieldTag{name: field.Name}
	for _, tagSupport := range tagSupports {
		s, ok := field.Tag.Lookup(tagSupport)
		if !ok {
			continue
		}
		values := strings.Split(s, ",")
		if values[0] == "-" {
			result.ignored = true
		} else if values[0] != "" {
			result.name = values[0]
		}
		for _, option := range values[1:] {
			switch strings.TrimSpace(option) {
			case inline, squash:
				result.inline = true
			case omitempty:
				result.omitempty = true
			}
		}
		break
	}
	return result
}

func buildEnvVariable(parts []string) string {
	newParts := make([]string, len(parts))
	for i, s := range parts {
		newParts[i] = strings.ToUpper(s)
	}
	return strings.Join(newParts, "_")
}

// containsPrefix returns true if at least one environment variable starts with the parts followed by an underscore.
func containsPrefix(parts []string) bool {
	prefix := buildEnvVariable(parts) + "_"
	for _, e := range os.Environ() {
		key, _, ok := strings.Cut(e, "=")
		if !ok {
			continue
		}
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}
