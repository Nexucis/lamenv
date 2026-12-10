// Package lamenv is proposing a way to support the environment variable for Golang
// Using this package, you can encode or decode the environment variable with a proper Golang structure.
//
// Source code and other details for the project are available at GitHub:
//
//   https://github.com/Nexucis/lamenv
//
package lamenv

import (
	"os"
	"reflect"
	"strings"
)

var defaultTagSupported = []string{
	"yaml", "json", "mapstructure",
}

// The Unmarshaler interface may be implemented by types to customize their
// behavior when being unmarshaled from a series of environment varialb.
//
// parts is the list of prefix that would composed the final environment variables.
// Note: for the moment, customize the way to decode a type may not work when using a map.
// The main reason is because the system is then not able to determinate which key it has to use when unmarshalling a map.
//
// For an element of a slice, or a field with the omitempty option that isn't inline (or squash),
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
//
// If an error is returned by MarshalEnv, the marshaling procedure stops
// and returns with the provided error.
type Marshaler interface {
	MarshalEnv(parts []string) error
}

// Unmarshal is looking at the object to guess which environment variable is matching.
//
// Maps and pointers (to a struct, string, int, etc) are accepted as object.
// If an internal pointer within a struct is not initialized,
// the lamenv package will initialize it if necessary for unmarshalling the provided data.
// The object parameter must not be nil.
// The parts can be used to inject a prefix of the environment variable
//
// Struct fields are only unmarshalled if they are exported (have an
// upper case first letter), and are unmarshalled using the field name
// uppercased as the default key. Custom keys can be defined via the
// "json", "yaml" and "mapstructure" name in the field tag.
// If multiple tag name are defined, "json" is considered at first, then "yaml" and finally "mapstructure".
// A field with the omitempty option is only decoded, and so a pointer only initialized,
// when an environment variable can be decoded into it: a variable named after a string, a bool,
// an integer (except a uintptr) or a float (or a value implementing encoding.TextUnmarshaler),
// a variable of the first element of a slice (like APP_HOSTS_0, or APP_HOSTS_0_NAME for a slice of struct),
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
// Example of how to use it with the following environment variables available:
//    MY_PREFIX_A = 1
//    MY_PREFIX_B = 2
//
//    type T struct {
//    	F int `json:"a,omitempty"`
//    	B int
//    }
//    var t T
//    lamenv.Unmarshal(&t, []string{"MY_PREFIX"})
func Unmarshal(object interface{}, parts []string) error {
	return New().Unmarshal(object, parts)
}

// Marshal serializes the value provided into a series of environment variable.
// The series of environment variable generated will reflect the structure of the value itself
// Maps and pointers (to struct, string, int, etc) are accepted as the object parameter.
//
// Struct fields are only marshalled if they are exported (have an upper case
// first letter), and are marshalled using the field name uppercased as the
// default key. Custom keys may be defined via the "json", "yaml" or "mapstructure" (by default) name in the field
// tag: the content preceding the first comma is used as the key, and the
// following comma-separated options are used to tweak the marshalling process.
//
//
// The field tag format accepted is:
//
//     `(...) json|yaml|mapstructure:"[<key>][,<flag1>[,<flag2>]]" (...)`
//
// The following flags are currently supported:
//
//     omitempty              Only include the field if it's not set to the zero
//                            value for the type or to empty slices or maps.
//                            Zero valued structs will be omitted if all their public
//                            fields are zero.
//
//     inline or squash       Inline the field, which must be a struct,
//                            causing all of its fields or keys to be processed as if
//                            they were part of the outer struct.
//
// In addition, if the key is "-", the field is ignored.
//
// parts is the list of prefix of the future environment variable. It can be empty.
func Marshal(object interface{}, parts []string) error {
	return New().Marshal(object, parts)
}

// Lamenv is the exported struct of the package that can be used to fine-tune the way to unmarshall the different struct.
type Lamenv struct {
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
	env map[string]bool
}

// New is the method to use to initialize the struct Lamenv.
// The struct can then be fine tuned using the appropriate exported method.
func New() *Lamenv {
	env := make(map[string]bool)
	for _, e := range os.Environ() {
		envSplit := strings.SplitN(e, "=", 2)
		if len(envSplit) != 2 {
			continue
		}
		env[envSplit[0]] = true
	}
	return &Lamenv{
		tagSupports: []string{
			"yaml", "json", "mapstructure",
		},
		env: env,
	}
}

// Unmarshal reads the object to guess and find the appropriate environment variable to use for the decoding.
// Once the environment variable matching the field looked is found, it will unmarshall the value and the set the field with it.
func (l *Lamenv) Unmarshal(object interface{}, parts []string) error {
	return l.decode(reflect.ValueOf(object), parts)
}

func (l *Lamenv) Marshal(object interface{}, parts []string) error {
	return l.encode(reflect.ValueOf(object), parts)
}

// AddTagSupport modify the current tag list supported by adding the one passed as a parameter.
// If you prefer to override the default tag list supported by Lamenv, use the method OverrideTagSupport instead.
func (l *Lamenv) AddTagSupport(tags ...string) *Lamenv {
	l.tagSupports = append(l.tagSupports, tags...)
	return l
}

// OverrideTagSupport overrides the current tag list supported by the one passed as a parameter.
// If you prefer to add new tag supported instead of overriding the current list, use the method AddTagSupport instead.
func (l *Lamenv) OverrideTagSupport(tags ...string) *Lamenv {
	l.tagSupports = tags
	return l
}

func (l *Lamenv) lookupTag(tag reflect.StructTag) ([]string, bool) {
	return lookupTag(tag, l.tagSupports)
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

func lookupTag(tag reflect.StructTag, tagSupports []string) ([]string, bool) {
	for _, tagSupport := range tagSupports {
		if s, ok := tag.Lookup(tagSupport); ok {
			return strings.Split(s, ","), ok
		}
	}
	return nil, false
}

func buildEnvVariable(parts []string) string {
	newParts := make([]string, len(parts))
	for i, s := range parts {
		newParts[i] = strings.ToUpper(s)
	}
	return strings.Join(newParts, "_")
}

// containStr returns true if s is one element of series
func containStr(series []string, s string) bool {
	for _, str := range series {
		if str == s {
			return true
		}
	}
	return false
}

// containsPrefix returns true if at least one environment variable starts with the parts followed by an underscore.
func containsPrefix(parts []string) bool {
	prefix := buildEnvVariable(parts) + "_"
	for _, e := range os.Environ() {
		envSplit := strings.SplitN(e, "=", 2)
		if len(envSplit) != 2 {
			continue
		}
		if strings.HasPrefix(envSplit[0], prefix) {
			return true
		}
	}
	return false
}
