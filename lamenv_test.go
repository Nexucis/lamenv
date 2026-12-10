package lamenv

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

var (
	duration3h    = 3 * time.Hour
	durationEmpty = time.Duration(0)
	port8080      = 8080
	date20260102  = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
)

// This type is a dummy alias of string which proves that encoding.TextUnmarshaler and encoding.TextMarshaler can be
// implemented for custom encoding/decoding.
// It replaces "foo" with "bar" when unmarshalling and "bar" with "foo" when marshalling.
type dummyString string

func (s *dummyString) UnmarshalText(text []byte) error {
	*s = dummyString(strings.Replace(string(text), "foo", "bar", -1))
	return nil
}

func (s *dummyString) MarshalText() ([]byte, error) {
	return []byte(strings.Replace(string(*s), "bar", "foo", -1)), nil
}

// valueString is a string implementing Unmarshaler: it is decoded from the variable <prefix>_VALUE,
// to prove that a custom implementation can use any variable starting with its prefix.
type valueString string

func (s *valueString) UnmarshalEnv(parts []string) error {
	*s = valueString(os.Getenv(buildEnvVariable(append(parts, "VALUE"))))
	return nil
}

// envString is a string implementing Unmarshaler: it is decoded from the variable named after its prefix.
type envString string

func (s *envString) UnmarshalEnv(parts []string) error {
	*s = envString(os.Getenv(buildEnvVariable(parts)))
	return nil
}

// The inline fields of these structs are decoded with the name of the struct.
type inlinedDate struct {
	At time.Time `json:"at,inline"`
}

type squashedEnvString struct {
	Value envString `mapstructure:",squash"`
}

type inlinedRange struct {
	Range inlinedDate `json:"range,inline"`
}

// hiddenDate has an inline field reading the name of the struct, but it is not exported.
type hiddenDate struct {
	At time.Time `json:"at,inline"`
}

// proxyWithIgnoredInline has inline fields that are not decoded, so they read no variable.
type proxyWithIgnoredInline struct {
	hiddenDate `mapstructure:",squash"`
	Ignored    time.Time `mapstructure:"-,squash"`
	URL        string    `json:"url"`
}

// proxyWithUndecodedInline has inline fields of kinds that decode doesn't decode, so they read no variable.
type proxyWithUndecodedInline struct {
	Any   interface{} `json:"any,inline"`
	Array [2]int      `json:"array,inline"`
	URL   string      `json:"url"`
}

// inlinedDatePointer has an inline pointer field reading the name of the struct.
type inlinedDatePointer struct {
	At *time.Time `json:"at,inline"`
}

// datePointer is a pointer to a type implementing encoding.TextUnmarshaler, but it has no method itself:
// decode decodes the struct it points to from its fields.
type datePointer *time.Time

// selfInlined is inlined into itself.
type selfInlined struct {
	Self *selfInlined `json:"self,inline"`
	Name string       `json:"name"`
}

// envAndTextString implements both Unmarshaler and encoding.TextUnmarshaler.
// Unmarshaler has the priority, so it is decoded from the variable <prefix>_VALUE.
type envAndTextString string

func (s *envAndTextString) UnmarshalEnv(parts []string) error {
	*s = envAndTextString(os.Getenv(buildEnvVariable(append(parts, "VALUE"))))
	return nil
}

func (s *envAndTextString) UnmarshalText(text []byte) error {
	*s = envAndTextString("text " + string(text))
	return nil
}

func TestUnmarshalWithOverriding(t *testing.T) {
	type InlineStruct struct {
		A string `json:"a"`
		B string `json:"b"`
	}
	type complexStruct struct {
		InlineStruct `json:",inline"`
		C            string `json:"c"`
	}
	type finalStruct struct {
		Slice []*complexStruct `json:"slice"`
		D     string           `json:"d"`
		F     string           `json:"f"`
	}

	testSuite := []struct {
		title  string
		jason  string
		env    map[string]string
		result finalStruct
	}{
		{
			title: "",
			jason: `
{
  "d": "not empty",
  "slice": [
    {
      "a": "not empty"
    }
  ]
}
`,
			env: map[string]string{
				"SLICE_0_B": "from env",
				"SLICE_1_A": "from env",
			},
			result: finalStruct{
				Slice: []*complexStruct{
					{
						InlineStruct: InlineStruct{
							A: "not empty",
							B: "from env",
						},
						C: "",
					},
					{
						InlineStruct: InlineStruct{
							A: "from env",
						},
					},
				},
				D: "not empty",
				F: "",
			},
		},
	}

	for _, test := range testSuite {
		t.Run(test.title, func(t *testing.T) {
			for k, v := range test.env {
				_ = os.Setenv(k, v)
			}
			c := &finalStruct{}
			assert.NoError(t, json.Unmarshal([]byte(test.jason), c))
			assert.NoError(t, Unmarshal(c, []string{}))
			assert.Equal(t, test.result, *c)
			for k := range test.env {
				_ = os.Unsetenv(k)
			}
		})
	}

}

func TestUnmarshal(t *testing.T) {
	testSuites := []struct {
		title  string
		parts  []string
		config interface{}
		env    map[string]string
		result interface{}
	}{
		{
			title: "simple config with native type",
			config: &struct {
				A     int
				A1    int8
				A2    int16
				A3    int32
				B     uint
				B1    uint
				B2    uint
				B3    uint
				C     bool
				Title string
			}{},
			env: map[string]string{
				"A":     "78945613",
				"A1":    "-1",
				"A2":    "-123",
				"A3":    "456789",
				"B":     "78945613",
				"B1":    "1",
				"B2":    "123",
				"B3":    "456789",
				"C":     "true",
				"TITLE": "my title",
			},
			result: &struct {
				A     int
				A1    int8
				A2    int16
				A3    int32
				B     uint
				B1    uint
				B2    uint
				B3    uint
				C     bool
				Title string
			}{
				A:     78945613,
				A1:    -1,
				A2:    -123,
				A3:    456789,
				B:     78945613,
				B1:    1,
				B2:    123,
				B3:    456789,
				C:     true,
				Title: "my title",
			},
		},
		{
			title: "same simple config with native type with prefix",
			config: &struct {
				A     int
				A1    int8
				A2    int16
				A3    int32
				B     uint
				B1    uint
				B2    uint
				B3    uint
				C     bool
				Title string
			}{},
			parts: []string{"PREFIX"},
			env: map[string]string{
				"PREFIX_A":     "78945613",
				"PREFIX_A1":    "-1",
				"PREFIX_A2":    "-123",
				"PREFIX_A3":    "456789",
				"PREFIX_B":     "78945613",
				"PREFIX_B1":    "1",
				"PREFIX_B2":    "123",
				"PREFIX_B3":    "456789",
				"PREFIX_C":     "true",
				"PREFIX_TITLE": "my title",
			},
			result: &struct {
				A     int
				A1    int8
				A2    int16
				A3    int32
				B     uint
				B1    uint
				B2    uint
				B3    uint
				C     bool
				Title string
			}{
				A:     78945613,
				A1:    -1,
				A2:    -123,
				A3:    456789,
				B:     78945613,
				B1:    1,
				B2:    123,
				B3:    456789,
				C:     true,
				Title: "my title",
			},
		},
		{
			title: "same simple config with multiple tag support",
			config: &struct {
				A     int   `yaml:"a"`
				A1    int8  `json:"a_1"`
				A2    int16 `mapstructure:"a_2"`
				A3    int32 `yaml:"a_3"`
				B     uint
				B1    uint
				B2    uint
				B3    uint
				C     bool
				Title string
			}{},
			parts: []string{"PREFIX"},
			env: map[string]string{
				"PREFIX_A":     "78945613",
				"PREFIX_A_1":   "-1",
				"PREFIX_A_2":   "-123",
				"PREFIX_A_3":   "456789",
				"PREFIX_B":     "78945613",
				"PREFIX_B1":    "1",
				"PREFIX_B2":    "123",
				"PREFIX_B3":    "456789",
				"PREFIX_C":     "true",
				"PREFIX_TITLE": "my title",
			},
			result: &struct {
				A     int   `yaml:"a"`
				A1    int8  `json:"a_1"`
				A2    int16 `mapstructure:"a_2"`
				A3    int32 `yaml:"a_3"`
				B     uint
				B1    uint
				B2    uint
				B3    uint
				C     bool
				Title string
			}{
				A:     78945613,
				A1:    -1,
				A2:    -123,
				A3:    456789,
				B:     78945613,
				B1:    1,
				B2:    123,
				B3:    456789,
				C:     true,
				Title: "my title",
			},
		},
		{
			title: "inner struct",
			config: &struct {
				Aptr *struct {
					InnerNode int `mapstructure:"inner_node"`
				} `mapstructure:"a_ptr"`
				A struct {
					A struct {
						A struct {
							SuperInnerNode int `mapstructure:"super_inner_node"`
						}
					}
				}
			}{},
			parts: []string{"PREFIX"},
			env: map[string]string{
				"PREFIX_A_PTR_INNER_NODE":       "1",
				"PREFIX_A_A_A_SUPER_INNER_NODE": "2",
			},
			result: &struct {
				Aptr *struct {
					InnerNode int `mapstructure:"inner_node"`
				} `mapstructure:"a_ptr"`
				A struct {
					A struct {
						A struct {
							SuperInnerNode int `mapstructure:"super_inner_node"`
						}
					}
				}
			}{
				Aptr: &struct {
					InnerNode int `mapstructure:"inner_node"`
				}{
					InnerNode: 1,
				},
				A: struct {
					A struct {
						A struct {
							SuperInnerNode int `mapstructure:"super_inner_node"`
						}
					}
				}{
					A: struct {
						A struct {
							SuperInnerNode int `mapstructure:"super_inner_node"`
						}
					}{
						A: struct {
							SuperInnerNode int `mapstructure:"super_inner_node"`
						}{
							SuperInnerNode: 2,
						},
					},
				},
			},
		},
		{
			title: "omitempty management for pointer",
			config: &struct {
				Ptr1 *struct {
					InnerNode int
				} `mapstructure:"ptr1,omitempty"` // the outcome is that the pointer shouldn't be initialized if the env doesn't exist
				Ptr2 *struct {
					InnerNode int
				} `mapstructure:"ptr2"` // here the pointer should be created even if the env doesn't exist
			}{},
			result: &struct {
				Ptr1 *struct {
					InnerNode int
				} `mapstructure:"ptr1,omitempty"`
				Ptr2 *struct {
					InnerNode int
				} `mapstructure:"ptr2"`
			}{
				Ptr2: &struct {
					InnerNode int
				}{},
			},
		},
		{
			title: "omitempty management for pointer 2",
			config: &struct {
				Ptr1 *struct {
					InnerNode int `mapstructure:"inner_node"`
				} `mapstructure:"ptr_1,omitempty"`
			}{},
			env: map[string]string{
				"PTR_1_INNER_NODE": "3",
			},
			result: &struct {
				Ptr1 *struct {
					InnerNode int `mapstructure:"inner_node"`
				} `mapstructure:"ptr_1,omitempty"`
			}{
				Ptr1: &struct {
					InnerNode int `mapstructure:"inner_node"`
				}{
					InnerNode: 3,
				},
			},
		},
		{
			title: "omitempty management for pointer 3",
			config: &struct {
				Ptr1 *struct {
					InnerNode int `mapstructure:"inner_node"`
				} `mapstructure:"ptr_1,  omitempty"` // so much space here, but it shouldn't cause an issue
			}{},
			env: map[string]string{
				"PTR_1_INNER_NODE": "3",
			},
			result: &struct {
				Ptr1 *struct {
					InnerNode int `mapstructure:"inner_node"`
				} `mapstructure:"ptr_1,  omitempty"`
			}{
				Ptr1: &struct {
					InnerNode int `mapstructure:"inner_node"`
				}{
					InnerNode: 3,
				},
			},
		},
		{
			title: "slice with native type",
			config: &struct {
				Slice []int
			}{},
			env: map[string]string{
				"SLICE_0": "3",
				"SLICE_1": "2",
			},
			result: &struct {
				Slice []int
			}{
				Slice: []int{3, 2},
			},
		},
		{
			title: "slice of struct",
			config: &struct {
				Slice []struct {
					InnerNode int `mapstructure:"inner_node"`
				}
			}{},
			env: map[string]string{
				"SLICE_0_INNER_NODE": "5",
				"SLICE_1_INNER_NODE": "1",
			},
			result: &struct {
				Slice []struct {
					InnerNode int `mapstructure:"inner_node"`
				}
			}{
				Slice: []struct {
					InnerNode int `mapstructure:"inner_node"`
				}{
					{
						InnerNode: 5,
					},
					{
						InnerNode: 1,
					},
				},
			},
		},
		{
			title: "slice of pointer to struct",
			config: &struct {
				Slice []*struct {
					InnerNode int `mapstructure:"inner_node"`
				}
			}{},
			env: map[string]string{
				"SLICE_0_INNER_NODE": "5",
				"SLICE_1_INNER_NODE": "1",
			},
			result: &struct {
				Slice []*struct {
					InnerNode int `mapstructure:"inner_node"`
				}
			}{
				Slice: []*struct {
					InnerNode int `mapstructure:"inner_node"`
				}{
					{
						InnerNode: 5,
					},
					{
						InnerNode: 1,
					},
				},
			},
		},
		{
			title: "map of native type",
			config: &struct {
				Map  map[string]int
				Map2 map[string]float64
			}{},
			env: map[string]string{
				"MAP_LOL":        "5",
				"MAP2_SUPER_FUN": "1",
			},
			result: &struct {
				Map  map[string]int
				Map2 map[string]float64
			}{
				Map: map[string]int{
					"lol": 5,
				},
				Map2: map[string]float64{
					"super_fun": 1,
				},
			},
		},
		{
			title: "map of slice ignoring a variable that doesn't match the slice",
			parts: []string{"STRAY"},
			config: &struct {
				Map map[string][]string `json:"map"`
			}{},
			env: map[string]string{
				"STRAY_MAP_A_0":       "a",
				"STRAY_MAP_API_0_URL": "y",
				"STRAY_MAP_API_2_URL": "x",
			},
			result: &struct {
				Map map[string][]string `json:"map"`
			}{
				Map: map[string][]string{"a": {"a"}},
			},
		},
		{
			title: "map of slice of slices",
			parts: []string{"NESTED"},
			config: &struct {
				Map map[string][][]int `json:"map"`
			}{},
			env: map[string]string{
				"NESTED_MAP_K_0_0": "1",
				"NESTED_MAP_K_0_1": "2",
				"NESTED_MAP_K_1_0": "3",
			},
			result: &struct {
				Map map[string][][]int `json:"map"`
			}{
				Map: map[string][][]int{"k": {{1, 2}, {3}}},
			},
		},
		{
			title: "map of complex type",
			config: &struct {
				Map map[string]struct {
					InnerNode int `mapstructure:"inner_node"`
				}
				Map2 map[string][]int
			}{},
			env: map[string]string{
				"MAP_LOL_INNER_NODE": "5",
				"MAP_PGM_INNER_NODE": "6",
				"MAP2_SUPER_FUN_0":   "1",
				"MAP2_SUPER_FUN_1":   "2",
				"MAP2_FUN_0":         "4",
				"MAP2_FUN_1":         "5",
			},
			result: &struct {
				Map map[string]struct {
					InnerNode int `mapstructure:"inner_node"`
				}
				Map2 map[string][]int
			}{
				Map: map[string]struct {
					InnerNode int `mapstructure:"inner_node"`
				}{
					"lol": {InnerNode: 5},
					"pgm": {InnerNode: 6},
				},
				Map2: map[string][]int{
					"super_fun": {1, 2},
					"fun":       {4, 5},
				},
			},
		},
		{
			title: "map of complex type 2",
			config: &struct {
				Map map[string]struct {
					My struct {
						Key       string
						InnerNode []struct {
							Map map[string]string
						} `mapstructure:"inner_node"`
					}
				}
			}{},
			env: map[string]string{
				"MAP_MY_KEY_MY_KEY":                        "lol",
				"MAP_MY_MY_MY_KEY":                         "gg",
				"MAP_MY_MY_MY_INNER_NODE_0_MAP_INNER_NODE": "5",
				"MAP_MY_MY_MY_MY_KEY":                      "gg",
			},
			result: &struct {
				Map map[string]struct {
					My struct {
						Key       string
						InnerNode []struct {
							Map map[string]string
						} `mapstructure:"inner_node"`
					}
				}
			}{
				Map: map[string]struct {
					My struct {
						Key       string
						InnerNode []struct{ Map map[string]string } `mapstructure:"inner_node"`
					}
				}{
					"my_key": {
						My: struct {
							Key       string
							InnerNode []struct{ Map map[string]string } `mapstructure:"inner_node"`
						}{
							Key: "lol",
						},
					},
					"my_my": {
						My: struct {
							Key       string
							InnerNode []struct{ Map map[string]string } `mapstructure:"inner_node"`
						}{
							Key: "gg",
							InnerNode: []struct{ Map map[string]string }{
								{
									Map: map[string]string{
										"inner_node": "5",
									},
								},
							},
						},
					},
					"my_my_my": {
						My: struct {
							Key       string
							InnerNode []struct{ Map map[string]string } `mapstructure:"inner_node"`
						}{
							Key: "gg",
						},
					},
				},
			},
		},
		{
			title: "map of struct with a field named like its parent",
			config: &struct {
				Map map[string]struct {
					A struct {
						A int `json:"a"`
					} `json:"a"`
				} `json:"map"`
			}{},
			env: map[string]string{
				"MAP_K_A_A": "1",
			},
			result: &struct {
				Map map[string]struct {
					A struct {
						A int `json:"a"`
					} `json:"a"`
				} `json:"map"`
			}{
				Map: map[string]struct {
					A struct {
						A int `json:"a"`
					} `json:"a"`
				}{
					"k": {A: struct {
						A int `json:"a"`
					}{A: 1}},
				},
			},
		},
		{
			title: "map of struct with a key ending with the name of another field",
			parts: []string{"SIBLING"},
			config: &struct {
				Map map[string]struct {
					A struct {
						X int `json:"x"`
					} `json:"a"`
					B struct {
						Y int `json:"y"`
					} `json:"b"`
				} `json:"map"`
			}{},
			env: map[string]string{
				// B has no field A, so the only possible key is "k_b".
				"SIBLING_MAP_K_B_A_X": "5",
			},
			result: &struct {
				Map map[string]struct {
					A struct {
						X int `json:"x"`
					} `json:"a"`
					B struct {
						Y int `json:"y"`
					} `json:"b"`
				} `json:"map"`
			}{
				Map: map[string]struct {
					A struct {
						X int `json:"x"`
					} `json:"a"`
					B struct {
						Y int `json:"y"`
					} `json:"b"`
				}{
					"k_b": {A: struct {
						X int `json:"x"`
					}{X: 5}},
				},
			},
		},
		{
			title: "squash",
			config: &struct {
				S struct {
					A int
					B uint
				} `mapstructure:",inline"`
				S2 struct {
					C float64 `mapstructure:"c,omitempty"`
					D string
				} `mapstructure:",squash"`
			}{},
			env: map[string]string{
				"A": "0",
				"B": "0",
				"D": "awesome string",
			},
			result: &struct {
				S struct {
					A int
					B uint
				} `mapstructure:",inline"`
				S2 struct {
					C float64 `mapstructure:"c,omitempty"`
					D string
				} `mapstructure:",squash"`
			}{
				S: struct {
					A int
					B uint
				}{
					A: 0,
					B: 0,
				},
				S2: struct {
					C float64 `mapstructure:"c,omitempty"`
					D string
				}{
					D: "awesome string",
				},
			},
		},
		{
			title: "time.Duration",
			parts: []string{"DURATION"},
			config: &struct {
				A time.Duration
				B *time.Duration
				C time.Duration
				D *time.Duration
				E time.Duration  `mapstructure:"e,omitempty"`
				F *time.Duration `mapstructure:"f,omitempty"`
			}{},
			env: map[string]string{
				"DURATION_A": "60s",
				"DURATION_B": "3h",
			},
			result: &struct {
				A time.Duration
				B *time.Duration
				C time.Duration
				D *time.Duration
				E time.Duration  `mapstructure:"e,omitempty"`
				F *time.Duration `mapstructure:"f,omitempty"`
			}{
				A: 1 * time.Minute,
				B: &duration3h,
				C: durationEmpty,
				D: &durationEmpty,
				E: durationEmpty,
				// F is omitempty and no environment variable DURATION_F exists, so the pointer is not initialized.
				F: nil,
			},
		},
		{
			title: "encoding.TextUnmarshaler",
			config: &struct {
				A dummyString
			}{},
			env: map[string]string{
				"A": "foofoofoo",
			},
			result: &struct {
				A dummyString
			}{
				A: "barbarbar",
			},
		},
		{
			title: "omitempty ignores a variable only containing the field name",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Proxy *struct {
					URL string `json:"url"`
				} `json:"proxy,omitempty"`
			}{},
			env: map[string]string{
				"MY_PREFIX_MATCH_PROXY": "http://example.invalid",
				// it contains the prefix of the field followed by an underscore, but doesn't start with it.
				"MY_PREFIX_MATCH_PROXY_URL": "http://example.invalid",
			},
			result: &struct {
				Proxy *struct {
					URL string `json:"url"`
				} `json:"proxy,omitempty"`
			}{},
		},
		{
			title: "omitempty ignores a variable starting with a longer name",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Proxy *struct {
					URL string `json:"url"`
				} `json:"proxy,omitempty"`
			}{},
			env: map[string]string{
				"PREFIX_MATCH_PROXYS_URL": "http://example.invalid",
			},
			result: &struct {
				Proxy *struct {
					URL string `json:"url"`
				} `json:"proxy,omitempty"`
			}{},
		},
		{
			title: "slice ignores a variable only containing the slice name",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Slice []string
			}{},
			env: map[string]string{
				"OTHER_PREFIX_MATCH_SLICE_0": "x",
			},
			result: &struct {
				Slice []string
			}{},
		},
		{
			title: "slice stops at a missing index even if a longer index starts with it",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Slice []string
			}{},
			env: map[string]string{
				"PREFIX_MATCH_SLICE_0": "a",
				// there is no index 1, so the slice stops after the index 0.
				"PREFIX_MATCH_SLICE_10": "b",
			},
			result: &struct {
				Slice []string
			}{
				Slice: []string{"a"},
			},
		},
		{
			title: "omitempty ignores the variables of a sibling field for a single value",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Port         *int           `json:"port,omitempty"`
				PortRange    []int          `json:"port_range"`
				Timeout      *time.Duration `json:"timeout,omitempty"`
				TimeoutGrace time.Duration  `json:"timeout_grace"`
				Date         *time.Time     `json:"date,omitempty"`
				DateFormat   string         `json:"date_format"`
			}{},
			env: map[string]string{
				"PREFIX_MATCH_PORT_RANGE_0":  "80",
				"PREFIX_MATCH_TIMEOUT_GRACE": "5s",
				"PREFIX_MATCH_DATE_FORMAT":   "x",
			},
			result: &struct {
				Port         *int           `json:"port,omitempty"`
				PortRange    []int          `json:"port_range"`
				Timeout      *time.Duration `json:"timeout,omitempty"`
				TimeoutGrace time.Duration  `json:"timeout_grace"`
				Date         *time.Time     `json:"date,omitempty"`
				DateFormat   string         `json:"date_format"`
			}{
				PortRange:    []int{80},
				TimeoutGrace: 5 * time.Second,
				DateFormat:   "x",
			},
		},
		{
			title: "omitempty decodes a single value when its variable exists",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Port    *int           `json:"port,omitempty"`
				Timeout *time.Duration `json:"timeout,omitempty"`
				Date    *time.Time     `json:"date,omitempty"`
			}{},
			env: map[string]string{
				"PREFIX_MATCH_PORT":    "8080",
				"PREFIX_MATCH_TIMEOUT": "3h",
				"PREFIX_MATCH_DATE":    "2026-01-02T03:04:05Z",
			},
			result: &struct {
				Port    *int           `json:"port,omitempty"`
				Timeout *time.Duration `json:"timeout,omitempty"`
				Date    *time.Time     `json:"date,omitempty"`
			}{
				Port:    &port8080,
				Timeout: &duration3h,
				Date:    &date20260102,
			},
		},
		{
			title: "omitempty decodes an Unmarshaler when a variable starts with its name",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Custom *valueString `json:"custom,omitempty"`
			}{},
			env: map[string]string{
				"PREFIX_MATCH_CUSTOM_VALUE": "x",
			},
			result: &struct {
				Custom *valueString `json:"custom,omitempty"`
			}{
				Custom: func() *valueString { v := valueString("x"); return &v }(),
			},
		},
		{
			title: "omitempty decodes an Unmarshaler when a variable is named after it",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Custom *envString `json:"custom,omitempty"`
			}{},
			env: map[string]string{
				"PREFIX_MATCH_CUSTOM": "x",
			},
			result: &struct {
				Custom *envString `json:"custom,omitempty"`
			}{
				Custom: func() *envString { v := envString("x"); return &v }(),
			},
		},
		{
			title: "omitempty ignores an Unmarshaler when no variable is named after it or starts with its name",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Custom  *valueString  `json:"custom,omitempty"`
				Customs []valueString `json:"customs,omitempty"`
			}{},
			env: map[string]string{
				// these variables only add letters to the name of the field or of the first element of the slice.
				"PREFIX_MATCH_CUSTOMFILE":    "x",
				"PREFIX_MATCH_CUSTOMS_0FILE": "x",
			},
			result: &struct {
				Custom  *valueString  `json:"custom,omitempty"`
				Customs []valueString `json:"customs,omitempty"`
			}{},
		},
		{
			title: "omitempty ignores a variable named after a struct",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Proxy *struct {
					URL string `json:"url"`
				} `json:"proxy,omitempty"`
			}{},
			env: map[string]string{
				"PREFIX_MATCH_PROXY": "http://example.invalid",
			},
			result: &struct {
				Proxy *struct {
					URL string `json:"url"`
				} `json:"proxy,omitempty"`
			}{},
		},
		{
			title: "omitempty ignores a variable named after a slice",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Hosts *[]string `json:"hosts,omitempty"`
			}{},
			env: map[string]string{
				"PREFIX_MATCH_HOSTS": "a",
			},
			result: &struct {
				Hosts *[]string `json:"hosts,omitempty"`
			}{},
		},
		{
			title: "omitempty ignores a variable named after a map",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Labels map[string]string `json:"labels,omitempty"`
			}{},
			env: map[string]string{
				"PREFIX_MATCH_LABELS": "a",
			},
			result: &struct {
				Labels map[string]string `json:"labels,omitempty"`
			}{},
		},
		{
			title: "omitempty decodes a slice and a map from the variables of their elements",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Hosts  []string          `json:"hosts,omitempty"`
				Labels map[string]string `json:"labels,omitempty"`
			}{},
			env: map[string]string{
				"PREFIX_MATCH_HOSTS_0":  "a",
				"PREFIX_MATCH_LABELS_K": "b",
			},
			result: &struct {
				Hosts  []string          `json:"hosts,omitempty"`
				Labels map[string]string `json:"labels,omitempty"`
			}{
				Hosts:  []string{"a"},
				Labels: map[string]string{"k": "b"},
			},
		},
		{
			title: "omitempty ignores the variables of a sibling field for a slice",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Hosts     *[]string `json:"hosts,omitempty"`
				HostsMode string    `json:"hosts_mode"`
			}{},
			env: map[string]string{
				// a slice reads its elements from the index 0, and there is no variable for it.
				"PREFIX_MATCH_HOSTS_MODE": "x",
			},
			result: &struct {
				Hosts     *[]string `json:"hosts,omitempty"`
				HostsMode string    `json:"hosts_mode"`
			}{
				HostsMode: "x",
			},
		},
		{
			title: "omitempty initializes a struct when the variable of a sibling field starts with its name",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Proxy *struct {
					URL string `json:"url"`
				} `json:"proxy,omitempty"`
				ProxyMode string `json:"proxy_mode"`
			}{},
			env: map[string]string{
				// Only the prefix of a struct is checked: the variable can be read into it as far as this check knows.
				"PREFIX_MATCH_PROXY_MODE": "x",
			},
			result: &struct {
				Proxy *struct {
					URL string `json:"url"`
				} `json:"proxy,omitempty"`
				ProxyMode string `json:"proxy_mode"`
			}{
				Proxy: &struct {
					URL string `json:"url"`
				}{},
				ProxyMode: "x",
			},
		},
		{
			title: "omitempty decodes a type implementing both Unmarshaler and encoding.TextUnmarshaler like an Unmarshaler",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Custom *envAndTextString `json:"custom,omitempty"`
			}{},
			env: map[string]string{
				// no variable is named after the field, which is enough for an Unmarshaler.
				"PREFIX_MATCH_CUSTOM_VALUE": "x",
			},
			result: &struct {
				Custom *envAndTextString `json:"custom,omitempty"`
			}{
				Custom: func() *envAndTextString { v := envAndTextString("x"); return &v }(),
			},
		},
		{
			title: "omitempty decodes a slice of struct from the variables of its first element",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Servers []struct {
					Name string `json:"name"`
				} `json:"servers,omitempty"`
			}{},
			env: map[string]string{
				// no variable is named after the first element, only after its fields.
				"PREFIX_MATCH_SERVERS_0_NAME": "a",
			},
			result: &struct {
				Servers []struct {
					Name string `json:"name"`
				} `json:"servers,omitempty"`
			}{
				Servers: []struct {
					Name string `json:"name"`
				}{{Name: "a"}},
			},
		},
		{
			title: "omitempty decodes a struct from the variable read by its inline fields",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Date   *inlinedDate       `json:"date,omitempty"`
				Custom *squashedEnvString `json:"custom,omitempty"`
				Window *inlinedRange      `json:"window,omitempty"`
			}{},
			env: map[string]string{
				// the inline fields are decoded with the name of their struct, so they read these variables.
				"PREFIX_MATCH_DATE":   "2026-01-02T03:04:05Z",
				"PREFIX_MATCH_CUSTOM": "x",
				"PREFIX_MATCH_WINDOW": "2026-01-02T03:04:05Z",
			},
			result: &struct {
				Date   *inlinedDate       `json:"date,omitempty"`
				Custom *squashedEnvString `json:"custom,omitempty"`
				Window *inlinedRange      `json:"window,omitempty"`
			}{
				Date:   &inlinedDate{At: date20260102},
				Custom: &squashedEnvString{Value: "x"},
				Window: &inlinedRange{Range: inlinedDate{At: date20260102}},
			},
		},
		{
			title: "omitempty decodes a struct from the variable read by an inline pointer field",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Date *inlinedDatePointer `json:"date,omitempty"`
			}{},
			env: map[string]string{
				"PREFIX_MATCH_DATE": "2026-01-02T03:04:05Z",
			},
			result: &struct {
				Date *inlinedDatePointer `json:"date,omitempty"`
			}{
				Date: &inlinedDatePointer{At: &date20260102},
			},
		},
		{
			title: "omitempty ignores a variable named after a struct when no decoded inline field reads it",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Proxy *proxyWithIgnoredInline `json:"proxy,omitempty"`
			}{},
			env: map[string]string{
				"PREFIX_MATCH_PROXY": "2026-01-02T03:04:05Z",
			},
			result: &struct {
				Proxy *proxyWithIgnoredInline `json:"proxy,omitempty"`
			}{},
		},
		{
			title: "omitempty ignores a variable named after a struct when its field named inline isn't inlined",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Named *struct {
					Mode string `json:"inline"`
				} `json:"named,omitempty"`
			}{},
			// only the options of a tag make a field inline: the field Mode reads PREFIX_MATCH_NAMED_INLINE.
			env: map[string]string{
				"PREFIX_MATCH_NAMED": "x",
			},
			result: &struct {
				Named *struct {
					Mode string `json:"inline"`
				} `json:"named,omitempty"`
			}{},
		},
		{
			title: "omitempty decodes a value of every kind read from a single variable",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				String  string  `json:"string,omitempty"`
				Bool    bool    `json:"bool,omitempty"`
				Int     int     `json:"int,omitempty"`
				Int8    int8    `json:"int8,omitempty"`
				Int16   int16   `json:"int16,omitempty"`
				Int32   int32   `json:"int32,omitempty"`
				Int64   int64   `json:"int64,omitempty"`
				Uint    uint    `json:"uint,omitempty"`
				Uint8   uint8   `json:"uint8,omitempty"`
				Uint16  uint16  `json:"uint16,omitempty"`
				Uint32  uint32  `json:"uint32,omitempty"`
				Uint64  uint64  `json:"uint64,omitempty"`
				Float32 float32 `json:"float32,omitempty"`
				Float64 float64 `json:"float64,omitempty"`
			}{},
			env: map[string]string{
				"PREFIX_MATCH_STRING":  "a",
				"PREFIX_MATCH_BOOL":    "true",
				"PREFIX_MATCH_INT":     "-1",
				"PREFIX_MATCH_INT8":    "-8",
				"PREFIX_MATCH_INT16":   "-16",
				"PREFIX_MATCH_INT32":   "-32",
				"PREFIX_MATCH_INT64":   "-64",
				"PREFIX_MATCH_UINT":    "1",
				"PREFIX_MATCH_UINT8":   "8",
				"PREFIX_MATCH_UINT16":  "16",
				"PREFIX_MATCH_UINT32":  "32",
				"PREFIX_MATCH_UINT64":  "64",
				"PREFIX_MATCH_FLOAT32": "0.5",
				"PREFIX_MATCH_FLOAT64": "0.25",
			},
			result: &struct {
				String  string  `json:"string,omitempty"`
				Bool    bool    `json:"bool,omitempty"`
				Int     int     `json:"int,omitempty"`
				Int8    int8    `json:"int8,omitempty"`
				Int16   int16   `json:"int16,omitempty"`
				Int32   int32   `json:"int32,omitempty"`
				Int64   int64   `json:"int64,omitempty"`
				Uint    uint    `json:"uint,omitempty"`
				Uint8   uint8   `json:"uint8,omitempty"`
				Uint16  uint16  `json:"uint16,omitempty"`
				Uint32  uint32  `json:"uint32,omitempty"`
				Uint64  uint64  `json:"uint64,omitempty"`
				Float32 float32 `json:"float32,omitempty"`
				Float64 float64 `json:"float64,omitempty"`
			}{
				String:  "a",
				Bool:    true,
				Int:     -1,
				Int8:    -8,
				Int16:   -16,
				Int32:   -32,
				Int64:   -64,
				Uint:    1,
				Uint8:   8,
				Uint16:  16,
				Uint32:  32,
				Uint64:  64,
				Float32: 0.5,
				Float64: 0.25,
			},
		},
		{
			title: "omitempty ignores a variable named after a value of a kind that is not decoded",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Uintptr *uintptr                  `json:"uintptr,omitempty"`
				Complex *complex128               `json:"complex,omitempty"`
				Array   *[2]int                   `json:"array,omitempty"`
				Any     *interface{}              `json:"any,omitempty"`
				Pointer **int                     `json:"pointer,omitempty"`
				Proxy   *proxyWithUndecodedInline `json:"proxy,omitempty"`
			}{},
			// decode reads nothing into these kinds, nor into a pointer to a pointer, so the pointers are left nil.
			env: map[string]string{
				"PREFIX_MATCH_UINTPTR": "1",
				"PREFIX_MATCH_COMPLEX": "1",
				"PREFIX_MATCH_ARRAY":   "1",
				"PREFIX_MATCH_ANY":     "1",
				"PREFIX_MATCH_POINTER": "1",
				"PREFIX_MATCH_PROXY":   "1",
			},
			result: &struct {
				Uintptr *uintptr                  `json:"uintptr,omitempty"`
				Complex *complex128               `json:"complex,omitempty"`
				Array   *[2]int                   `json:"array,omitempty"`
				Any     *interface{}              `json:"any,omitempty"`
				Pointer **int                     `json:"pointer,omitempty"`
				Proxy   *proxyWithUndecodedInline `json:"proxy,omitempty"`
			}{},
		},
		{
			title: "omitempty ignores a variable named after a value of a named pointer type",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Date datePointer `json:"date,omitempty"`
			}{},
			// decode doesn't decode the field from this variable, since datePointer doesn't implement encoding.TextUnmarshaler.
			env: map[string]string{
				"PREFIX_MATCH_DATE": "2026-01-02T03:04:05Z",
			},
			result: &struct {
				Date datePointer `json:"date,omitempty"`
			}{},
		},
		{
			title: "omitempty doesn't apply to an inline field",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Date *inlinedDate `json:"date,inline,omitempty"`
			}{},
			// an inline field is decoded with the name of its struct, whatever its options.
			env: map[string]string{},
			result: &struct {
				Date *inlinedDate `json:"date,inline,omitempty"`
			}{
				Date: &inlinedDate{},
			},
		},
		{
			title: "omitempty ignores a struct inlined into itself",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Node *selfInlined `json:"node,omitempty"`
			}{},
			// looking for a variable read by the inline fields must stop, as no variable exists.
			env: map[string]string{},
			result: &struct {
				Node *selfInlined `json:"node,omitempty"`
			}{},
		},
	}
	for _, test := range testSuites {
		t.Run(test.title, func(t *testing.T) {
			// set env
			for k, v := range test.env {
				_ = os.Setenv(k, v)
			}
			err := Unmarshal(test.config, test.parts)
			assert.Nil(t, err)
			assert.Equal(t, test.result, test.config)
			// unset env
			for k := range test.env {
				_ = os.Unsetenv(k)
			}
		})
	}
}

func TestUnmarshalNumberRange(t *testing.T) {
	type limits struct {
		I   int
		I8  int8
		I16 int16
		I32 int32
		I64 int64
		U   uint
		U8  uint8
		U16 uint16
		U32 uint32
		U64 uint64
		F32 float32
		F64 float64
	}
	testSuites := []struct {
		title  string
		config interface{}
		env    map[string]string
		result interface{}
		err    error
	}{
		{
			title:  "lower limits of each type",
			config: &limits{},
			env: map[string]string{
				"NUM_I":   strconv.Itoa(math.MinInt),
				"NUM_I8":  "-128",
				"NUM_I16": "-32768",
				"NUM_I32": "-2147483648",
				"NUM_I64": "-9223372036854775808",
				"NUM_U":   "0",
				"NUM_U8":  "0",
				"NUM_U16": "0",
				"NUM_U32": "0",
				"NUM_U64": "0",
				"NUM_F32": "-3.4028235e38",
				"NUM_F64": "-1.7976931348623157e308",
			},
			result: &limits{
				I:   math.MinInt,
				I8:  math.MinInt8,
				I16: math.MinInt16,
				I32: math.MinInt32,
				I64: math.MinInt64,
				U:   0,
				U8:  0,
				U16: 0,
				U32: 0,
				U64: 0,
				F32: -math.MaxFloat32,
				F64: -math.MaxFloat64,
			},
		},
		{
			title:  "upper limits of each type",
			config: &limits{},
			env: map[string]string{
				"NUM_I":   strconv.Itoa(math.MaxInt),
				"NUM_I8":  "127",
				"NUM_I16": "32767",
				"NUM_I32": "2147483647",
				"NUM_I64": "9223372036854775807",
				"NUM_U":   strconv.FormatUint(math.MaxUint, 10),
				"NUM_U8":  "255",
				"NUM_U16": "65535",
				"NUM_U32": "4294967295",
				"NUM_U64": "18446744073709551615",
				"NUM_F32": "3.4028235e38",
				"NUM_F64": "1.7976931348623157e308",
			},
			result: &limits{
				I:   math.MaxInt,
				I8:  math.MaxInt8,
				I16: math.MaxInt16,
				I32: math.MaxInt32,
				I64: math.MaxInt64,
				U:   math.MaxUint,
				U8:  math.MaxUint8,
				U16: math.MaxUint16,
				U32: math.MaxUint32,
				U64: math.MaxUint64,
				F32: math.MaxFloat32,
				F64: math.MaxFloat64,
			},
		},
		{
			title:  "int8 too big",
			config: &struct{ A int8 }{},
			env:    map[string]string{"NUM_A": "128"},
			err:    strconv.ErrRange,
		},
		{
			title:  "int8 too small",
			config: &struct{ A int8 }{},
			env:    map[string]string{"NUM_A": "-129"},
			err:    strconv.ErrRange,
		},
		{
			title:  "int16 too big",
			config: &struct{ A int16 }{},
			env:    map[string]string{"NUM_A": "32768"},
			err:    strconv.ErrRange,
		},
		{
			title:  "int16 too small",
			config: &struct{ A int16 }{},
			env:    map[string]string{"NUM_A": "-32769"},
			err:    strconv.ErrRange,
		},
		{
			title:  "int32 too big",
			config: &struct{ A int32 }{},
			env:    map[string]string{"NUM_A": "2147483648"},
			err:    strconv.ErrRange,
		},
		{
			title:  "int32 too small",
			config: &struct{ A int32 }{},
			env:    map[string]string{"NUM_A": "-2147483649"},
			err:    strconv.ErrRange,
		},
		{
			title:  "uint8 too big",
			config: &struct{ A uint8 }{},
			env:    map[string]string{"NUM_A": "256"},
			err:    strconv.ErrRange,
		},
		{
			title:  "uint8 negative",
			config: &struct{ A uint8 }{},
			env:    map[string]string{"NUM_A": "-1"},
			err:    strconv.ErrRange,
		},
		{
			title:  "uint64 negative beyond the range of an int64",
			config: &struct{ A uint64 }{},
			env:    map[string]string{"NUM_A": "-99999999999999999999"},
			err:    strconv.ErrRange,
		},
		{
			title:  "uint8 negative with spaces around it",
			config: &struct{ A uint8 }{},
			env:    map[string]string{"NUM_A": " -1 "},
			err:    strconv.ErrRange,
		},
		{
			title:  "uint8 negative zero",
			config: &struct{ A uint8 }{},
			// -0 is not a negative number, but like strconv.ParseUint, a number without a sign is expected.
			env: map[string]string{"NUM_A": "-0"},
			err: strconv.ErrSyntax,
		},
		{
			title:  "uint8 not a number",
			config: &struct{ A uint8 }{},
			env:    map[string]string{"NUM_A": "-a"},
			err:    strconv.ErrSyntax,
		},
		{
			title:  "uint8 negative hexadecimal",
			config: &struct{ A uint8 }{},
			// like for a signed field, only a decimal number is a number.
			env: map[string]string{"NUM_A": "-0x1"},
			err: strconv.ErrSyntax,
		},
		{
			title:  "uint64 negative, not a number, starting with digits beyond the range of a uint64",
			config: &struct{ A uint64 }{},
			// strconv.ParseInt returns a range error for it: it reads the digits as a uint64, and stops at the one
			// overflowing it, before reading the x. isNegativeInteger looks at the whole value, so the x makes it a syntax error.
			env: map[string]string{"NUM_A": "-99999999999999999999x"},
			err: strconv.ErrSyntax,
		},
		{
			title:  "int8 not a number starting with too many digits",
			config: &struct{ A int8 }{},
			// its digits alone are out of the range of an int8, but the value isn't a number.
			env: map[string]string{"NUM_A": "300ms"},
			err: strconv.ErrSyntax,
		},
		{
			title:  "int8 not a number starting with digits beyond the range of a uint64",
			config: &struct{ A int8 }{},
			// strconv.ParseInt reads the digits as a uint64, and stops at the one overflowing it, before reading the x.
			env: map[string]string{"NUM_A": "99999999999999999999x"},
			err: strconv.ErrRange,
		},
		{
			title:  "int8 not a number starting with digits beyond the range of an int64 only",
			config: &struct{ A int8 }{},
			// its digits fit in a uint64, so strconv.ParseInt reads them all, then the x.
			env: map[string]string{"NUM_A": "9223372036854775808x"},
			err: strconv.ErrSyntax,
		},
		{
			title:  "int8 negative, not a number, starting with too many digits",
			config: &struct{ A int8 }{},
			env:    map[string]string{"NUM_A": "-256x"},
			err:    strconv.ErrSyntax,
		},
		{
			title:  "uint16 not a number starting with too many digits",
			config: &struct{ A uint16 }{},
			env:    map[string]string{"NUM_A": "70000 # max"},
			err:    strconv.ErrSyntax,
		},
		{
			title:  "uint16 too big",
			config: &struct{ A uint16 }{},
			env:    map[string]string{"NUM_A": "65536"},
			err:    strconv.ErrRange,
		},
		{
			title:  "uint32 too big",
			config: &struct{ A uint32 }{},
			env:    map[string]string{"NUM_A": "4294967296"},
			err:    strconv.ErrRange,
		},
		{
			title:  "int64 too big",
			config: &struct{ A int64 }{},
			env:    map[string]string{"NUM_A": "9223372036854775808"},
			err:    strconv.ErrRange,
		},
		{
			title:  "int64 too small",
			config: &struct{ A int64 }{},
			env:    map[string]string{"NUM_A": "-9223372036854775809"},
			err:    strconv.ErrRange,
		},
		{
			title:  "uint64 too big",
			config: &struct{ A uint64 }{},
			env:    map[string]string{"NUM_A": "18446744073709551616"},
			err:    strconv.ErrRange,
		},
		{
			title:  "float64 too big",
			config: &struct{ A float64 }{},
			env:    map[string]string{"NUM_A": "1e309"},
			err:    strconv.ErrRange,
		},
		{
			title:  "float32 too big",
			config: &struct{ A float32 }{},
			env:    map[string]string{"NUM_A": "1e40"},
			err:    strconv.ErrRange,
		},
		{
			title:  "float32 too small",
			config: &struct{ A float32 }{},
			env:    map[string]string{"NUM_A": "-1e40"},
			err:    strconv.ErrRange,
		},
		{
			title:  "float32 too close to zero",
			config: &struct{ A float32 }{A: 1},
			// like strconv.ParseFloat, a number too close to zero is rounded to zero without an error.
			env:    map[string]string{"NUM_A": "1e-50"},
			result: &struct{ A float32 }{A: 0},
		},
		{
			title: "numbers with spaces around them",
			config: &struct {
				A int8
				B float32
				C uint8
			}{},
			env: map[string]string{"NUM_A": " -5 ", "NUM_B": " 1.5 ", "NUM_C": "\t5\n"},
			result: &struct {
				A int8
				B float32
				C uint8
			}{A: -5, B: 1.5, C: 5},
		},
	}
	for _, test := range testSuites {
		t.Run(test.title, func(t *testing.T) {
			for k, v := range test.env {
				t.Setenv(k, v)
			}
			err := Unmarshal(test.config, []string{"NUM"})
			if test.err != nil {
				assert.ErrorIs(t, err, test.err)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, test.result, test.config)
		})
	}
}

func TestMarshal(t *testing.T) {
	testSuite := []struct {
		title  string
		conf   interface{}
		parts  []string
		result map[string]string
		// resultNotExist is a list of environment variable that shouldn't exist
		// it's typically for testing the omitempty part
		resultNotExist []string
	}{
		{
			title: "native type",
			conf:  5,
			parts: []string{"MY_PREFIX"},
			result: map[string]string{
				"MY_PREFIX": "5",
			},
		},
		{
			title: "simple config",
			conf: &struct {
				A     int
				A1    int8
				A2    int16
				A3    int32
				B     uint
				B1    uint
				B2    uint
				B3    uint
				C     bool
				D     float64
				Title string
			}{
				A:     78945613,
				A1:    -1,
				A2:    -123,
				A3:    456789,
				B:     78945613,
				B1:    1,
				B2:    123,
				B3:    456789,
				C:     true,
				D:     1,
				Title: "my title",
			},
			result: map[string]string{
				"A":     "78945613",
				"A1":    "-1",
				"A2":    "-123",
				"A3":    "456789",
				"B":     "78945613",
				"B1":    "1",
				"B2":    "123",
				"B3":    "456789",
				"C":     "true",
				"D":     "1.000000",
				"TITLE": "my title",
			},
		},
		{
			title: "simple config with multiple tag support",
			conf: &struct {
				A     int
				A1    int8  `json:"a_1"`
				A2    int16 `yaml:"a_2"`
				A3    int32 `mapstructure:"a_3"`
				B     uint
				B1    uint
				B2    uint `json:"b_2" yaml:"b_2" mapstructure:"b_2"`
				B3    uint
				C     bool
				D     float64
				Title string
			}{
				A:     78945613,
				A1:    -1,
				A2:    -123,
				A3:    456789,
				B:     78945613,
				B1:    1,
				B2:    123,
				B3:    456789,
				C:     true,
				D:     1,
				Title: "my title",
			},
			result: map[string]string{
				"A":     "78945613",
				"A_1":   "-1",
				"A_2":   "-123",
				"A_3":   "456789",
				"B":     "78945613",
				"B1":    "1",
				"B_2":   "123",
				"B3":    "456789",
				"C":     "true",
				"D":     "1.000000",
				"TITLE": "my title",
			},
		},
		{
			title: "inner struct",
			parts: []string{"PREFIX"},
			conf: &struct {
				Aptr *struct {
					InnerNode int `mapstructure:"inner_node"`
				} `mapstructure:"a_ptr"`
				A struct {
					A struct {
						A struct {
							SuperInnerNode int `mapstructure:"super_inner_node"`
						}
					}
				}
			}{
				Aptr: &struct {
					InnerNode int `mapstructure:"inner_node"`
				}{
					InnerNode: 1,
				},
				A: struct {
					A struct {
						A struct {
							SuperInnerNode int `mapstructure:"super_inner_node"`
						}
					}
				}{
					A: struct {
						A struct {
							SuperInnerNode int `mapstructure:"super_inner_node"`
						}
					}{
						A: struct {
							SuperInnerNode int `mapstructure:"super_inner_node"`
						}{
							SuperInnerNode: 2,
						},
					},
				},
			},
			result: map[string]string{
				"PREFIX_A_PTR_INNER_NODE":       "1",
				"PREFIX_A_A_A_SUPER_INNER_NODE": "2",
			},
		},
		{
			title: "slice with native type",
			conf: &struct {
				Slice []int
			}{
				Slice: []int{3, 2},
			},
			result: map[string]string{
				"SLICE_0": "3",
				"SLICE_1": "2",
			},
		},
		{
			title: "slice of struct",
			conf: &struct {
				Slice []struct {
					InnerNode int `mapstructure:"inner_node"`
				}
			}{
				Slice: []struct {
					InnerNode int `mapstructure:"inner_node"`
				}{
					{
						InnerNode: 5,
					},
					{
						InnerNode: 1,
					},
				},
			},
			result: map[string]string{
				"SLICE_0_INNER_NODE": "5",
				"SLICE_1_INNER_NODE": "1",
			},
		},
		{
			title: "slice of pointer to struct",
			conf: &struct {
				Slice []*struct {
					InnerNode int `mapstructure:"inner_node"`
				}
			}{
				Slice: []*struct {
					InnerNode int `mapstructure:"inner_node"`
				}{
					{
						InnerNode: 5,
					},
					{
						InnerNode: 1,
					},
				},
			},
			result: map[string]string{
				"SLICE_0_INNER_NODE": "5",
				"SLICE_1_INNER_NODE": "1",
			},
		},
		{
			title: "map of native type",
			conf: &struct {
				Map  map[string]int
				Map2 map[string]float64
			}{
				Map: map[string]int{
					"lol": 5,
				},
				Map2: map[string]float64{
					"super_fun": 1,
				},
			},
			result: map[string]string{
				"MAP_LOL":        "5",
				"MAP2_SUPER_FUN": "1.000000",
			},
		},
		{
			title: "map of complex type",
			conf: &struct {
				Map map[string]struct {
					InnerNode int `mapstructure:"inner_node"`
				}
				Map2 map[string][]int
			}{
				Map: map[string]struct {
					InnerNode int `mapstructure:"inner_node"`
				}{
					"lol": {InnerNode: 5},
					"pgm": {InnerNode: 6},
				},
				Map2: map[string][]int{
					"super_fun": {1, 2},
					"fun":       {4, 5},
				},
			},
			result: map[string]string{
				"MAP_LOL_INNER_NODE": "5",
				"MAP_PGM_INNER_NODE": "6",
				"MAP2_SUPER_FUN_0":   "1",
				"MAP2_SUPER_FUN_1":   "2",
				"MAP2_FUN_0":         "4",
				"MAP2_FUN_1":         "5",
			},
		},
		{
			title: "map of complex type 2",
			conf: &struct {
				Map map[string]struct {
					My struct {
						Key       string
						InnerNode []struct {
							Map map[string]string
						} `mapstructure:"inner_node"`
					}
				}
			}{
				Map: map[string]struct {
					My struct {
						Key       string
						InnerNode []struct{ Map map[string]string } `mapstructure:"inner_node"`
					}
				}{
					"my_key": {
						My: struct {
							Key       string
							InnerNode []struct{ Map map[string]string } `mapstructure:"inner_node"`
						}{
							Key: "lol",
						},
					},
					"my_my": {
						My: struct {
							Key       string
							InnerNode []struct{ Map map[string]string } `mapstructure:"inner_node"`
						}{
							Key: "gg",
							InnerNode: []struct{ Map map[string]string }{
								{
									Map: map[string]string{
										"inner_node": "5",
									},
								},
							},
						},
					},
					"my_my_my": {
						My: struct {
							Key       string
							InnerNode []struct{ Map map[string]string } `mapstructure:"inner_node"`
						}{
							Key: "gg",
						},
					},
				},
			},
			result: map[string]string{
				"MAP_MY_KEY_MY_KEY":                        "lol",
				"MAP_MY_MY_MY_KEY":                         "gg",
				"MAP_MY_MY_MY_INNER_NODE_0_MAP_INNER_NODE": "5",
				"MAP_MY_MY_MY_MY_KEY":                      "gg",
			},
		},
		{
			title: "omitempty management",
			conf: &struct {
				Slice []string `mapstructure:"slice,omitempty"`
				Ptr1  *struct {
					InnerNode int `mapstructure:"inner_node"`
				} `mapstructure:"ptr_1,omitempty"`
				Ptr2 *struct {
					InnerNode int `mapstructure:"inner_node"`
				} `mapstructure:"ptr_2,omitempty"`
				Title string            `yaml:"title,omitempty"`
				Map   map[string]string `json:"map,omitempty"`
				A     uint              `json:"A,omitempty"`
				B     int               `json:"B,omitempty"`
				C     float64           `json:"C,omitempty"`
				D     struct {
					b uint
					A int `json:"A,omitempty"`
				} `json:"D,omitempty"`
				E bool `json:"e,omitempty"`
			}{
				Ptr2: &struct {
					InnerNode int `mapstructure:"inner_node"`
				}{
					InnerNode: 2,
				},
			},
			result: map[string]string{
				"PTR_2_INNER_NODE": "2",
			},
			resultNotExist: []string{
				"SLICE",
				"PTR_1_INNER_NODE",
				"TITLE",
				"MAP",
				"A",
				"B",
				"C",
				"D_A",
				"D_b",
				"E",
			},
		},
		{
			title: "squash",
			conf: &struct {
				S struct {
					A int
					B uint
				} `mapstructure:",inline"`
				S2 struct {
					C float64 `mapstructure:"c,omitempty"`
					D string
				} `mapstructure:",squash"`
			}{
				S: struct {
					A int
					B uint
				}{
					A: 0,
					B: 0,
				},
				S2: struct {
					C float64 `mapstructure:"c,omitempty"`
					D string
				}{
					D: "awesome string",
				},
			},
			result: map[string]string{
				"A": "0",
				"B": "0",
				"D": "awesome string",
			},
			resultNotExist: []string{
				"C",
			},
		},
		{
			title: "time.Duration",
			conf: &struct {
				A time.Duration
				B *time.Duration
				C time.Duration
				D *time.Duration
				E time.Duration  `mapstructure:"e,omitempty"`
				F *time.Duration `mapstructure:"f,omitempty"`
				G *time.Duration `mapstructure:"g,omitempty"`
			}{
				A: 1 * time.Minute,
				B: &duration3h,
				C: durationEmpty,
				D: &durationEmpty,
				E: durationEmpty,
				F: &durationEmpty,
				G: nil,
			},
			result: map[string]string{
				"A": "1m0s",
				"B": "3h0m0s",
				"C": "0s",
				"D": "0s",
				"F": "0s", // a zero value in a pointer is considered as an explicit set so not omitted
			},
			resultNotExist: []string{
				"E",
				"G",
			},
		},
		{
			title: "encoding.TextMarshaler",
			conf: &struct {
				A dummyString
			}{
				A: "barbarbar",
			},
			result: map[string]string{
				"A": "foofoofoo",
			},
		},
	}
	for _, test := range testSuite {
		t.Run(test.title, func(t *testing.T) {
			err := Marshal(test.conf, test.parts)
			assert.NoError(t, err)
			for k, v := range test.result {
				assert.Equal(t, v, os.Getenv(k))
			}
			for _, e := range test.resultNotExist {
				_, ok := os.LookupEnv(e)
				assert.False(t, ok, fmt.Sprintf("variable %s exists and it shouldn't", e))
			}
			for k := range test.result {
				_ = os.Unsetenv(k)
			}
		})
	}
}

// address is a struct implementing encoding.TextUnmarshaler, decoded from a variable like "localhost:80".
// Only the variable named after it is read, but the parser guessing the keys of a map sees its fields.
type address struct {
	Host string `json:"host"`
	Port string `json:"port"`
}

func (a *address) UnmarshalText(text []byte) error {
	a.Host, a.Port, _ = strings.Cut(string(text), ":")
	return nil
}

// secretString implements Unmarshaler: it reads the variable named after it,
// without the map decoding it knowing that this variable is read.
type secretString string

func (s *secretString) UnmarshalEnv(parts []string) error {
	*s = secretString(os.Getenv(buildEnvVariable(parts)))
	return nil
}

func TestUnmarshalMapWithAmbiguousVariable(t *testing.T) {
	type inner struct {
		X int `json:"x"`
		Y int `json:"y"`
	}
	// DET_A_B_X alone is ambiguous for the type value: it can be the field X of the key "a_b" or the field B.X of the key "a".
	type value struct {
		A int   `json:"a"`
		X int   `json:"x"`
		B inner `json:"b"`
		Z int   `json:"z"`
	}
	type element struct {
		X int     `json:"x"`
		Z int     `json:"z"`
		B []inner `json:"b"`
	}
	type server struct {
		Address address `json:"address"`
		Host    string  `json:"host"`
		X       int     `json:"x"`
	}
	type withAddress struct {
		A int     `json:"a"`
		Z address `json:"z"`
	}
	type xOnly struct {
		X int `json:"x"`
	}
	type withSlice struct {
		L []xOnly `json:"l"`
		Y int     `json:"y"`
		X int     `json:"x"`
	}
	// DET_K_L_1_X can be the field X of the key "k_l_1", or the field X of the element L[1] of the key "k".
	// It doesn't fit the field L1, which only has the field Z.
	type withSliceAndField struct {
		X  int     `json:"x"`
		L  []inner `json:"l"`
		L1 struct {
			Z int `json:"z"`
		} `json:"l_1"`
	}
	type withNestedMap struct {
		B struct {
			M struct {
				K int `json:"k"`
			} `json:"m"`
		} `json:"b"`
		M map[string]int `json:"m"`
		Z int            `json:"z"`
	}
	// DET_A_B_C_K can be the key "k" of the map BC of the key "a", or the field C.K of the key "a_b".
	type withMapBC struct {
		BC map[string]int `json:"b_c"`
		C  struct {
			K int `json:"k"`
		} `json:"c"`
		X int `json:"x"`
		Z int `json:"z"`
	}
	type withMap struct {
		M map[string]value `json:"m"`
	}
	type withAddresses struct {
		X address `json:"x"`
		B address `json:"b_x"`
		Z int     `json:"z"`
		A int     `json:"a"`
	}
	type withSecret struct {
		Labels map[string]string `json:"labels"`
		Secret secretString      `json:"secret"`
	}
	type withInlined struct {
		S xOnly `json:",inline"`
		X int   `json:"x"`
		Y int   `json:"y"`
	}
	type iOnly struct {
		I int `json:"i"`
	}
	type withInterface struct {
		I interface{} `json:"i"`
		B iOnly       `json:"b"`
	}
	// DET_A_B_S alone is ambiguous for this type: it can be the field b_s of the key "a", or the field s of the key "a_b".
	type withSecretAndField struct {
		S  secretString `json:"s"`
		BS int          `json:"b_s"`
		X  int          `json:"x"`
	}
	type withArray struct {
		I [2]int `json:"i"`
		B iOnly  `json:"b"`
	}
	type fOnly struct {
		F int `json:"f"`
	}
	// The parser models the field F as a leaf, so DET_A_N_F can be the field F of the key "a_n", or N.F of the key "a".
	type withPtrPtr struct {
		N fOnly `json:"n"`
		F **int `json:"f"`
		X int   `json:"x"`
	}
	type withFunc struct {
		N fOnly  `json:"n"`
		F func() `json:"f"`
		X int    `json:"x"`
	}
	type withChan struct {
		N fOnly    `json:"n"`
		F chan int `json:"f"`
		X int      `json:"x"`
	}
	type withComplex64 struct {
		N fOnly     `json:"n"`
		F complex64 `json:"f"`
		X int       `json:"x"`
	}
	type withComplex128 struct {
		N fOnly      `json:"n"`
		F complex128 `json:"f"`
		X int        `json:"x"`
	}
	type withUintptr struct {
		N fOnly   `json:"n"`
		F uintptr `json:"f"`
		X int     `json:"x"`
	}
	leafEnv := map[string]string{
		"DET_A_N_X": "1",
		"DET_A_X":   "2",
		"DET_A_N_F": "3",
	}
	// The parser only finds the key "k_b" with DET_K_B_X (the field X), since it sees the fields of an address.
	// But the key "k" reads DET_K_B_X too, for its field B, like a field "listen_addr" next to a field "addr".
	type withTaggedAddressA struct {
		B address `json:"b_x"`
		X string  `json:"x"`
		A int     `json:"a"`
	}
	type withTaggedAddressZ struct {
		B address `json:"b_x"`
		X string  `json:"x"`
		Z int     `json:"z"`
	}
	testSuites := []struct {
		title string
		// config returns a new map to decode the environment variables into.
		config func() interface{}
		env    map[string]string
		result interface{}
		err    string
	}{
		{
			title:  "resolved by a variable of a parent field",
			config: func() interface{} { return &map[string]value{} },
			env: map[string]string{
				"DET_A_X":   "1",
				"DET_A_B_X": "2",
			},
			result: &map[string]value{"a": {X: 1, B: inner{X: 2}}},
		},
		{
			title:  "resolved by a variable of a sibling field",
			config: func() interface{} { return &map[string]value{} },
			env: map[string]string{
				"DET_A_B_X": "1",
				"DET_A_B_Y": "2",
			},
			result: &map[string]value{"a": {B: inner{X: 1, Y: 2}}},
		},
		{
			title:  "not resolved",
			config: func() interface{} { return &map[string]value{} },
			env: map[string]string{
				"DET_A_B_X": "1",
				"DET_C_B_X": "2",
			},
			err: "unable to choose the map key of the variable DET_A_B_X: too many possibilities available when choosing the key 'A'",
		},
		{
			title:  "read by several keys",
			config: func() interface{} { return &map[string]value{} },
			env: map[string]string{
				"DET_A_X":   "1",
				"DET_A_B_X": "2",
				// inner has no field Z, so DET_A_B_Z can only be the field Z of the key "a_b".
				"DET_A_B_Z": "3",
			},
			err: "the variable DET_A_B_X is read by several keys: 'a', 'a_b'",
		},
		{
			title:  "read by several keys before its turn",
			config: func() interface{} { return &map[string]value{} },
			env: map[string]string{
				// DET_A_A sorts before DET_A_B_X, so the key "a" reads DET_A_B_X before it is visited.
				"DET_A_A":   "1",
				"DET_A_B_X": "2",
				"DET_A_B_Z": "3",
			},
			err: "the variable DET_A_B_X is read by several keys: 'a', 'a_b'",
		},
		{
			title:  "read by several keys of a map of slices",
			config: func() interface{} { return &map[string][]element{} },
			env: map[string]string{
				"DET_A_0_X": "1",
				// it can be the field B[0].X of the first element of the key "a",
				// or the field X of the first element of the key "a_0_b".
				"DET_A_0_B_0_X": "2",
				"DET_A_0_B_0_Z": "3",
			},
			err: "the variable DET_A_0_B_0_X is read by several keys: 'a', 'a_0_b'",
		},
		{
			title:  "read by several keys through a nested map",
			config: func() interface{} { return &map[string]withMapBC{} },
			env: map[string]string{
				"DET_A_X":   "1",
				"DET_A_B_Z": "2",
				// The key "a" is decoded first, and its map BC reads it. Then the key "a_b" reads it for its field C.K.
				"DET_A_B_C_K": "3",
			},
			err: "the variable DET_A_B_C_K is read by several keys: 'a', 'a_b'",
		},
		{
			title:  "not read by a nested map of a key decoded after",
			config: func() interface{} { return &map[string]withNestedMap{} },
			env: map[string]string{
				// it can be the field B.M.K of the key "a", or the key "k" of the field M of the key "a_b".
				// The key "a" is decoded first and reads it. The map M of the key "a_b" only looks at the variables
				// not read yet, so it doesn't read it.
				"DET_A_B_M_K": "1",
				"DET_A_B_Z":   "2",
				"DET_A_M_X":   "3",
			},
			result: func() interface{} {
				a := withNestedMap{M: map[string]int{"x": 3}}
				a.B.M.K = 1
				return &map[string]withNestedMap{"a": a, "a_b": {M: map[string]int{}, Z: 2}}
			}(),
		},
		{
			title:  "read by several keys of a map in the value",
			config: func() interface{} { return &map[string]withMap{} },
			env: map[string]string{
				// they are all read to decode the key "k", and the map in its value reads DET_K_M_A_B_X for two keys.
				"DET_K_M_A_X":   "1",
				"DET_K_M_A_B_X": "2",
				"DET_K_M_A_B_Z": "3",
			},
			err: "the variable DET_K_M_A_B_X is read by several keys: 'a', 'a_b'",
		},
		{
			title:  "read by several keys through an encoding.TextUnmarshaler",
			config: func() interface{} { return &map[string]withAddresses{} },
			env: map[string]string{
				"DET_K_A": "1",
				// it can be the field B of the key "k", or the field X of the key "k_b".
				"DET_K_B_X": "h:1",
				"DET_K_B_Z": "2",
			},
			err: "the variable DET_K_B_X is read by several keys: 'k', 'k_b'",
		},
		{
			title:  "found again by a variable read by an Unmarshaler",
			config: func() interface{} { return &map[string]withSecret{} },
			env: map[string]string{
				"DET_API_LABELS_TEAM": "core",
				// The Unmarshaler reads it without the map knowing, so it still finds the key "api" afterwards.
				// Decoding this key again would lose the label, which the nested map already read.
				"DET_API_SECRET": "s",
			},
			result: &map[string]withSecret{"api": {Labels: map[string]string{"team": "core"}, Secret: "s"}},
		},
		{
			title:  "read twice by the same key",
			config: func() interface{} { return &map[string]withInlined{} },
			env: map[string]string{
				// it is read by the field X of the inlined struct, and by the field X.
				"DET_K_X": "1",
				"DET_K_Y": "2",
			},
			result: &map[string]withInlined{"k": {S: xOnly{X: 1}, X: 1, Y: 2}},
		},
		{
			title:  "not read by every key it can belong to",
			config: func() interface{} { return &map[string]server{} },
			env: map[string]string{
				// it can be the field Address.Host of the key "a", or the field Host of the key "a_address".
				// But the key "a" doesn't read it, because only DET_A_ADDRESS is read to decode the field Address.
				"DET_A_ADDRESS_HOST": "h",
				"DET_A_ADDRESS_X":    "2",
				"DET_A_X":            "1",
			},
			result: &map[string]server{
				"a":         {X: 1},
				"a_address": {Host: "h", X: 2},
			},
		},
		{
			title:  "found by a variable it doesn't read",
			config: func() interface{} { return &map[string]withAddress{} },
			env: map[string]string{
				"DET_B_A": "1",
				// it can only be the field Z.Host of the key "b", but only DET_B_Z is read to decode the field Z.
				// The key "b" is already decoded, so DET_B_Z_HOST is ignored.
				"DET_B_Z_HOST": "h",
			},
			result: &map[string]withAddress{"b": {A: 1}},
		},
		{
			title:  "not read by a key with a gap in the slice indexes",
			config: func() interface{} { return &map[string]withSlice{} },
			env: map[string]string{
				// it can be the field X of the key "k_l_1", or the field X of the element L[1] of the key "k".
				// But the key "k" doesn't read it, because the elements of a slice are read from the index 0.
				"DET_K_L_1_X": "11",
				"DET_K_L_1_Y": "5",
				"DET_K_Y":     "1",
			},
			result: &map[string]withSlice{
				"k":     {Y: 1},
				"k_l_1": {Y: 5, X: 11},
			},
		},
		{
			title:  "read by a key through an element after the first",
			config: func() interface{} { return &map[string]withSliceAndField{} },
			env: map[string]string{
				"DET_K_L_0_Y": "2",
				// The key "k" reads it as the field X of the element L[1],
				// so the key "k_l_1", only found through it, is skipped.
				"DET_K_L_1_X": "3",
			},
			result: &map[string]withSliceAndField{"k": {L: []inner{{Y: 2}, {X: 3}}}},
		},
		{
			title:  "not read by a field that isn't decoded",
			config: func() interface{} { return &map[string]withInterface{} },
			env: map[string]string{
				// it can only be the field B.I of the key "a", since the interface I is not decoded.
				// The key "a_b" doesn't read it, so it doesn't hide the key "a".
				"DET_A_B_I":   "1",
				"DET_A_B_B_I": "2",
			},
			result: &map[string]withInterface{
				"a":   {B: iOnly{I: 1}},
				"a_b": {B: iOnly{I: 2}},
			},
		},
		{
			title:  "not read by an array",
			config: func() interface{} { return &map[string]withArray{} },
			env: map[string]string{
				"DET_A_B_I":   "1",
				"DET_A_B_B_I": "2",
			},
			result: &map[string]withArray{
				"a":   {B: iOnly{I: 1}},
				"a_b": {B: iOnly{I: 2}},
			},
		},
		{
			title:  "not read by a pointer to a pointer",
			config: func() interface{} { return &map[string]withPtrPtr{} },
			env:    leafEnv,
			// decode allocates the pointer F, but only follows one pointer, so it doesn't decode the second one.
			result: &map[string]withPtrPtr{
				"a":   {N: fOnly{F: 3}, X: 2, F: new(*int)},
				"a_n": {X: 1, F: new(*int)},
			},
		},
		{
			title:  "not read by a func",
			config: func() interface{} { return &map[string]withFunc{} },
			env:    leafEnv,
			result: &map[string]withFunc{"a": {N: fOnly{F: 3}, X: 2}, "a_n": {X: 1}},
		},
		{
			title:  "not read by a chan",
			config: func() interface{} { return &map[string]withChan{} },
			env:    leafEnv,
			result: &map[string]withChan{"a": {N: fOnly{F: 3}, X: 2}, "a_n": {X: 1}},
		},
		{
			title:  "not read by a complex64",
			config: func() interface{} { return &map[string]withComplex64{} },
			env:    leafEnv,
			result: &map[string]withComplex64{"a": {N: fOnly{F: 3}, X: 2}, "a_n": {X: 1}},
		},
		{
			title:  "not read by a complex128",
			config: func() interface{} { return &map[string]withComplex128{} },
			env:    leafEnv,
			result: &map[string]withComplex128{"a": {N: fOnly{F: 3}, X: 2}, "a_n": {X: 1}},
		},
		{
			title:  "not read by a uintptr",
			config: func() interface{} { return &map[string]withUintptr{} },
			env:    leafEnv,
			result: &map[string]withUintptr{"a": {N: fOnly{F: 3}, X: 2}, "a_n": {X: 1}},
		},
		{
			title:  "finding a key only through a variable another key reads",
			config: func() interface{} { return &map[string]withTaggedAddressA{} },
			env: map[string]string{
				"DET_K_A": "1",
				// The key "k" is decoded first, since its name is shorter, and reads it.
				// The key "k_b" is then only found through a variable already read, so it isn't decoded.
				"DET_K_B_X": "h:1",
			},
			result: &map[string]withTaggedAddressA{"k": {B: address{Host: "h", Port: "1"}, A: 1}},
		},
		{
			title:  "read by several keys, one of them found through it and through its own variable",
			config: func() interface{} { return &map[string]withTaggedAddressZ{} },
			env: map[string]string{
				"DET_K_Z": "1",
				// The key "k" reads it first. The key "k_b" is decoded too, since DET_K_B_Z finds it, and reads it.
				"DET_K_B_X": "h:1",
				"DET_K_B_Z": "2",
			},
			err: "the variable DET_K_B_X is read by several keys: 'k', 'k_b'",
		},
		{
			title:  "finding a key only through a variable another key reads, sorted first",
			config: func() interface{} { return &map[string]withTaggedAddressZ{} },
			env: map[string]string{
				// It sorts before DET_K_Z, but the key "k" is still decoded first.
				"DET_K_B_X": "h:1",
				"DET_K_Z":   "1",
			},
			result: &map[string]withTaggedAddressZ{"k": {B: address{Host: "h", Port: "1"}, Z: 1}},
		},
		{
			title:  "read by several keys when one is an Unmarshaler",
			config: func() interface{} { return &map[string]withSecretAndField{} },
			env: map[string]string{
				"DET_A_X":   "1",
				"DET_A_B_X": "2",
				// An Unmarshaler reads the environment itself: the key "a_b" reads it without the map knowing.
				// So the key "a" reads it too, without an error.
				"DET_A_B_S": "7",
			},
			result: &map[string]withSecretAndField{
				"a":   {BS: 7, X: 1},
				"a_b": {S: "7", X: 2},
			},
		},
		{
			title:  "read by an Unmarshaler only",
			config: func() interface{} { return &map[string]withSecretAndField{} },
			env: map[string]string{
				"DET_A_B_X": "2",
				// The Unmarshaler of the key "a_b" reads it without the map knowing,
				// so it is still ambiguous once the key "a_b" is decoded.
				"DET_A_B_S": "7",
			},
			err: "unable to choose the map key of the variable DET_A_B_S: too many possibilities available when choosing the key 'A'",
		},
	}
	for _, test := range testSuites {
		t.Run(test.title, func(t *testing.T) {
			for k, v := range test.env {
				t.Setenv(k, v)
			}
			// The environment variables are stored in a map, which is iterated in a random order.
			// Decoding several times makes sure the result doesn't depend on this order.
			for i := 0; i < 50; i++ {
				config := test.config()
				err := Unmarshal(config, []string{"DET"})
				if test.err != "" {
					if !assert.EqualError(t, err, test.err) {
						return
					}
					continue
				}
				if !assert.NoError(t, err) || !assert.Equal(t, test.result, config) {
					return
				}
			}
		})
	}
}

func TestUnmarshalMapWithAmbiguousVariableWrapsTheParserError(t *testing.T) {
	type inner struct {
		X int `json:"x"`
	}
	// WRAP_A_B_X can be the field B.X of the key "a", or the field X of the key "a_b".
	type value struct {
		X int   `json:"x"`
		B inner `json:"b"`
	}
	t.Setenv("WRAP_A_B_X", "1")
	err := Unmarshal(&map[string]value{}, []string{"WRAP"})
	assert.EqualError(t, errors.Unwrap(err), "too many possibilities available when choosing the key 'A'")
}

// unmarshalerLamenv is the Lamenv that sharedDefaults and lamenvString use, like a Lamenv kept in a package variable.
var unmarshalerLamenv *Lamenv

// sharedDefaults implements Unmarshaler by reading a section shared by every key, SHARED_DEFAULT, with the same Lamenv.
type sharedDefaults struct {
	Timeout int
}

func (s *sharedDefaults) UnmarshalEnv(_ []string) error {
	var section struct {
		Timeout int `json:"timeout"`
	}
	err := unmarshalerLamenv.Unmarshal(&section, []string{"SHARED", "DEFAULT"})
	s.Timeout = section.Timeout
	return err
}

// lamenvString implements Unmarshaler by decoding the variable named after it with unmarshalerLamenv.
type lamenvString string

func (s *lamenvString) UnmarshalEnv(parts []string) error {
	var value string
	err := unmarshalerLamenv.Unmarshal(&value, parts)
	*s = lamenvString(value)
	return err
}

// passwordOrFile implements Unmarshaler like a password that can be given in a file instead: with unmarshalerLamenv,
// it reads the variable named after it, and the one ending with _FILE, which holds the path of the file.
type passwordOrFile struct {
	Password string
	File     string
}

func (p *passwordOrFile) UnmarshalEnv(parts []string) error {
	if err := unmarshalerLamenv.Unmarshal(&p.Password, parts); err != nil {
		return err
	}
	return unmarshalerLamenv.Unmarshal(&p.File, append(append([]string{}, parts...), "file"))
}

func TestUnmarshalMapWithVariableReadByUnmarshalerOfTheSameLamenv(t *testing.T) {
	// SAME_A_B_S can be the field S of the key "a_b", or the field BS of the key "a".
	type value struct {
		S  lamenvString `json:"s"`
		BS int          `json:"b_s"`
		X  int          `json:"x"`
	}
	// Unlike the variables read by a type reading the environment itself (see the type secretString),
	// the ones read with the same Lamenv are known.
	testSuites := []struct {
		title string
		// config returns a new map to decode the environment variables into.
		config func() interface{}
		env    map[string]string
		result interface{}
		err    string
	}{
		{
			title:  "read by several keys",
			config: func() interface{} { return &map[string]value{} },
			env: map[string]string{
				"SAME_A_X":   "1",
				"SAME_A_B_X": "2",
				"SAME_A_B_S": "7",
			},
			err: "the variable SAME_A_B_S is read by several keys: 'a', 'a_b'",
		},
		{
			title:  "read by an Unmarshaler only",
			config: func() interface{} { return &map[string]value{} },
			env: map[string]string{
				"SAME_A_B_X": "2",
				"SAME_A_B_S": "7",
			},
			result: &map[string]value{"a_b": {S: "7", X: 2}},
		},
		{
			title:  "read by several keys, as the variable named after one of them",
			config: func() interface{} { return &map[string]passwordOrFile{} },
			env: map[string]string{
				"SAME_DB": "secret",
				// It is the file of the key "db", and the password of the key "db_file", found through SAME_DB_FILE_FILE.
				"SAME_DB_FILE":      "/run/secrets/db",
				"SAME_DB_FILE_FILE": "/run/secrets/db_file",
			},
			err: "the variable SAME_DB_FILE is read by several keys: 'db', 'db_file'",
		},
	}
	for _, test := range testSuites {
		t.Run(test.title, func(t *testing.T) {
			for k, v := range test.env {
				t.Setenv(k, v)
			}
			for i := 0; i < 50; i++ {
				unmarshalerLamenv = New()
				config := test.config()
				err := unmarshalerLamenv.Unmarshal(config, []string{"SAME"})
				if test.err != "" {
					if !assert.EqualError(t, err, test.err) {
						return
					}
					continue
				}
				if !assert.NoError(t, err) || !assert.Equal(t, test.result, config) {
					return
				}
			}
		})
	}
}

func TestUnmarshalMapWithSharedVariableReadByUnmarshaler(t *testing.T) {
	type database struct {
		Host     string         `json:"host"`
		Defaults sharedDefaults `json:"defaults"`
	}
	// SHARED_DEFAULT_TIMEOUT is read for every key. But it isn't a variable of a key:
	// the variables of the key "d" are SHARED_D, and the ones starting with SHARED_D_.
	testSuites := []struct {
		title  string
		prefix []string
		env    map[string]string
		result map[string]database
	}{
		{
			title:  "outside the variables of the map",
			prefix: []string{"SHARED", "DB"},
			env: map[string]string{
				"SHARED_DEFAULT_TIMEOUT": "30",
				"SHARED_DB_A_HOST":       "ha",
				"SHARED_DB_B_HOST":       "hb",
			},
			result: map[string]database{
				"a": {Host: "ha", Defaults: sharedDefaults{Timeout: 30}},
				"b": {Host: "hb", Defaults: sharedDefaults{Timeout: 30}},
			},
		},
		{
			title:  "starting with the name of the keys",
			prefix: []string{"SHARED"},
			env: map[string]string{
				"SHARED_DEFAULT_TIMEOUT": "30",
				"SHARED_D_HOST":          "hd",
				"SHARED_DE_HOST":         "hde",
			},
			result: map[string]database{
				"d":  {Host: "hd", Defaults: sharedDefaults{Timeout: 30}},
				"de": {Host: "hde", Defaults: sharedDefaults{Timeout: 30}},
			},
		},
	}
	for _, test := range testSuites {
		t.Run(test.title, func(t *testing.T) {
			for k, v := range test.env {
				t.Setenv(k, v)
			}
			for i := 0; i < 50; i++ {
				unmarshalerLamenv = New()
				c := map[string]database{}
				if !assert.NoError(t, unmarshalerLamenv.Unmarshal(&c, test.prefix)) || !assert.Equal(t, test.result, c) {
					return
				}
			}
		})
	}
}

func TestUnmarshalMapWithKeyFoundThroughSharedSection(t *testing.T) {
	type database struct {
		Host     string         `json:"host"`
		Timeout  int            `json:"timeout"`
		Defaults sharedDefaults `json:"defaults"`
	}
	// SHARED_DEFAULT_TIMEOUT is the section sharedDefaults reads for every key, and the timeout of the key "default".
	// The other key only reads it through its Unmarshaler, so whether the key "default" is decoded
	// mustn't depend on whether the name of the other key sorts before or after it.
	for _, other := range []string{"A", "X"} {
		t.Run(other, func(t *testing.T) {
			t.Setenv("SHARED_DEFAULT_TIMEOUT", "30")
			t.Setenv("SHARED_"+other+"_HOST", "h")
			unmarshalerLamenv = New()
			c := map[string]database{}
			if assert.NoError(t, unmarshalerLamenv.Unmarshal(&c, []string{"SHARED"})) {
				assert.Equal(t, map[string]database{
					"default":              {Timeout: 30, Defaults: sharedDefaults{Timeout: 30}},
					strings.ToLower(other): {Host: "h", Defaults: sharedDefaults{Timeout: 30}},
				}, c)
			}
		})
	}
}

// fallbackURL implements Unmarshaler by decoding, with unmarshalerLamenv, the URL of the section its variable names.
type fallbackURL string

func (f *fallbackURL) UnmarshalEnv(parts []string) error {
	section, ok := os.LookupEnv(buildEnvVariable(parts))
	if !ok {
		return nil
	}
	var s struct {
		URL string `json:"url"`
	}
	err := unmarshalerLamenv.Unmarshal(&s, strings.Split(section, "_"))
	*f = fallbackURL(s.URL)
	return err
}

func TestUnmarshalMapWithKeyReadByAnotherKeyThroughTheSameLamenv(t *testing.T) {
	type service struct {
		URL      string      `json:"url"`
		Fallback fallbackURL `json:"fallback"`
	}
	// The key "primary" falls back on the other key. Whether that key sorts before or after "primary",
	// its variable is its own: the key "primary" only reads it through its Unmarshaler.
	for _, other := range []string{"BACKUP", "SECONDARY"} {
		t.Run(other, func(t *testing.T) {
			t.Setenv("FBK_PRIMARY_URL", "one")
			t.Setenv("FBK_PRIMARY_FALLBACK", "FBK_"+other)
			t.Setenv("FBK_"+other+"_URL", "two")
			unmarshalerLamenv = New()
			m := map[string]service{}
			if assert.NoError(t, unmarshalerLamenv.Unmarshal(&m, []string{"FBK"})) {
				assert.Equal(t, map[string]service{
					"primary":              {URL: "one", Fallback: "two"},
					strings.ToLower(other): {URL: "two"},
				}, m)
			}
		})
	}
}

// sharedLimits implements Unmarshaler by reading a section shared by every key, SHARED_DEFAULT, with the same Lamenv.
type sharedLimits struct {
	MaxConn int
}

func (s *sharedLimits) UnmarshalEnv(_ []string) error {
	var section struct {
		MaxConn int `json:"max_conn"`
	}
	err := unmarshalerLamenv.Unmarshal(&section, []string{"SHARED", "DEFAULT"})
	s.MaxConn = section.MaxConn
	return err
}

func TestUnmarshalMapWithAmbiguousSharedVariableReadByUnmarshaler(t *testing.T) {
	// SHARED_DEFAULT_MAX_CONN can be the field MaxConn of the key "default", or the field Conn of the key "default_max".
	// The key "a" reads it through its Unmarshaler, with the same Lamenv, so it doesn't fail,
	// even if it isn't a variable of the key "a".
	type pool struct {
		Host    string       `json:"host"`
		Conn    int          `json:"conn"`
		MaxConn int          `json:"max_conn"`
		Limits  sharedLimits `json:"limits"`
	}
	t.Setenv("SHARED_DEFAULT_MAX_CONN", "10")
	t.Setenv("SHARED_A_HOST", "h")
	unmarshalerLamenv = New()
	c := map[string]pool{}
	if assert.NoError(t, unmarshalerLamenv.Unmarshal(&c, []string{"SHARED"})) {
		assert.Equal(t, map[string]pool{"a": {Host: "h", Limits: sharedLimits{MaxConn: 10}}}, c)
	}
}

func TestUnmarshalMapDropsTheVariablesReadByItsKeys(t *testing.T) {
	type inner struct {
		B int `json:"b"`
	}
	type value struct {
		A int              `json:"a"`
		N map[string]inner `json:"n"`
	}
	t.Setenv("DROP_M_K_A", "1")
	t.Setenv("DROP_M_K_N_J_B", "2")
	// the key "l" is decoded after the key "k" and its inner key "j": what it reads is only recorded for it.
	t.Setenv("DROP_M_L_A", "3")
	var c struct {
		M map[string]value `json:"m"`
	}
	l := New()
	if !assert.NoError(t, l.Unmarshal(&c, []string{"DROP"})) {
		return
	}
	assert.Equal(t, map[string]value{
		"k": {A: 1, N: map[string]inner{"j": {B: 2}}},
		"l": {A: 3, N: map[string]inner{}},
	}, c.M)
	// A Lamenv kept to decode again doesn't keep the variables read by the keys of the maps decoded before.
	assert.NotZero(t, cap(l.keyReads))
	for depth, reads := range l.keyReads[:cap(l.keyReads)] {
		assert.Nil(t, reads, "variables read by a key at the depth %d", depth)
	}
}

func TestUnmarshalMapFillsTheKeysAlreadyThere(t *testing.T) {
	// Like a struct field or an element of a slice (see TestUnmarshalWithOverriding), the value of a key already in
	// the map is decoded in place: the variables read update it, and what they don't set keeps its value.
	type entry struct {
		L []string `json:"l"`
		B string   `json:"b"`
	}
	type withAddress struct {
		A address `json:"a"`
		B string  `json:"b"`
	}
	testSuites := []struct {
		title string
		// config is the map to decode the environment variables into, already filled.
		config interface{}
		env    map[string]string
		result interface{}
	}{
		{
			title:  "variable read",
			config: &map[string]entry{"k": {L: []string{"a", "b"}, B: "keep"}},
			env:    map[string]string{"FILL_K_L_0": "x"},
			result: &map[string]entry{"k": {L: []string{"x", "b"}, B: "keep"}},
		},
		{
			title:  "pointer",
			config: &map[string]*entry{"k": {B: "keep"}},
			env:    map[string]string{"FILL_K_L_0": "x"},
			result: &map[string]*entry{"k": {L: []string{"x"}, B: "keep"}},
		},
		{
			title:  "key found through a variable it doesn't read",
			config: &map[string]withAddress{"k": {A: address{Host: "h", Port: "1"}, B: "keep"}},
			// The parser sees the field port of the address, while the decoder only reads FILL_K_A.
			// So the key "k" is decoded, without reading anything.
			env:    map[string]string{"FILL_K_A_PORT": "2"},
			result: &map[string]withAddress{"k": {A: address{Host: "h", Port: "1"}, B: "keep"}},
		},
		{
			title:  "index without the index 0",
			config: &map[string][]string{"k": {"a", "b"}},
			// The decoder stops at the missing index 0, so it doesn't read the index 1.
			// Whether the parser finds the key "k" through it or not, the value of the key is left as it is.
			env:    map[string]string{"FILL_K_1": "x"},
			result: &map[string][]string{"k": {"a", "b"}},
		},
		{
			title:  "new key",
			config: &map[string]entry{"k": {B: "keep"}},
			env:    map[string]string{"FILL_J_B": "new"},
			result: &map[string]entry{"k": {B: "keep"}, "j": {B: "new"}},
		},
	}
	for _, test := range testSuites {
		t.Run(test.title, func(t *testing.T) {
			for k, v := range test.env {
				t.Setenv(k, v)
			}
			if assert.NoError(t, Unmarshal(test.config, []string{"FILL"})) {
				assert.Equal(t, test.result, test.config)
			}
		})
	}
}

func TestUnmarshalMapWithKeyOfNamedType(t *testing.T) {
	// The type of the keys can be any type whose kind is string, not only the type string.
	type name string
	type value struct {
		B bool `json:"b"`
	}
	t.Run("value decoded", func(t *testing.T) {
		t.Setenv("NAMED_K_B", "true")
		c := map[name]value{"j": {B: true}}
		assert.NotPanics(t, func() {
			assert.NoError(t, Unmarshal(&c, []string{"NAMED"}))
		})
		assert.Equal(t, map[name]value{"j": {B: true}, "k": {B: true}}, c)
	})
	t.Run("value not decoded", func(t *testing.T) {
		t.Setenv("NAMED_K_B", "maybe")
		c := map[name]value{}
		assert.NotPanics(t, func() {
			assert.ErrorContains(t, Unmarshal(&c, []string{"NAMED"}), `parsing "maybe": invalid syntax`)
		})
	})
}

func TestUnmarshalEveryNativeKind(t *testing.T) {
	// Each kind the method decodeNative decodes reads its variable.
	type natives struct {
		S   string  `json:"s"`
		B   bool    `json:"b"`
		I   int     `json:"i"`
		I8  int8    `json:"i8"`
		I16 int16   `json:"i16"`
		I32 int32   `json:"i32"`
		I64 int64   `json:"i64"`
		U   uint    `json:"u"`
		U8  uint8   `json:"u8"`
		U16 uint16  `json:"u16"`
		U32 uint32  `json:"u32"`
		U64 uint64  `json:"u64"`
		F32 float32 `json:"f32"`
		F64 float64 `json:"f64"`
	}
	for name, value := range map[string]string{
		"S": "s", "B": "true", "I": "-1", "I8": "-8", "I16": "-16", "I32": "-32", "I64": "-64",
		"U": "1", "U8": "8", "U16": "16", "U32": "32", "U64": "64", "F32": "0.5", "F64": "1.5",
	} {
		t.Setenv("NATIVE_"+name, value)
	}
	result := natives{}
	if assert.NoError(t, Unmarshal(&result, []string{"NATIVE"})) {
		assert.Equal(t, natives{
			S: "s", B: true, I: -1, I8: -8, I16: -16, I32: -32, I64: -64,
			U: 1, U8: 8, U16: 16, U32: 32, U64: 64, F32: 0.5, F64: 1.5,
		}, result)
	}
}

func TestLamenv_AddTagSupport(t *testing.T) {
	lam := New()
	lam.AddTagSupport("env")
	assert.Equal(t, append(defaultTagSupported, "env"), lam.tagSupports)
}

func TestLamenv_OverrideTagSupport(t *testing.T) {
	lam := New()
	lam.OverrideTagSupport("env")
	assert.Equal(t, []string{"env"}, lam.tagSupports)
}

func TestLamenv_UnmarshalSeveralTimes(t *testing.T) {
	type value struct {
		X int `json:"x"`
	}
	t.Setenv("TWICE_K_X", "1")
	l := New()
	for i := 1; i <= 2; i++ {
		c := map[string]value{}
		assert.NoError(t, l.Unmarshal(&c, []string{"TWICE"}))
		// Before the fix, the second call didn't see the variable, since the first call read it.
		assert.Equal(t, map[string]value{"k": {X: 1}}, c, "call %d", i)
		// The call drops the list of the variables not read when it ends.
		assert.Nil(t, l.env, "call %d", i)
	}
}

func TestLamenv_UnmarshalVariableSetAfterNew(t *testing.T) {
	l := New()
	// Before the fix, a map only saw the variables set when New was called.
	t.Setenv("LATE_K_X", "1")
	c := map[string]struct {
		X int `json:"x"`
	}{}
	assert.NoError(t, l.Unmarshal(&c, []string{"LATE"}))
	assert.Equal(t, 1, c["k"].X)
}

// reentrantLamenv is the Lamenv that reentrantField uses to decode its node.
var reentrantLamenv *Lamenv

type reentrantNode struct {
	Value string `json:"value"`
}

// reentrantField implements Unmarshaler by calling the method Unmarshal of the Lamenv decoding the struct holding it.
type reentrantField struct {
	N reentrantNode
}

func (r *reentrantField) UnmarshalEnv(parts []string) error {
	return reentrantLamenv.Unmarshal(&r.N, parts)
}

func TestLamenv_UnmarshalFromUnmarshaler(t *testing.T) {
	type value struct {
		MA struct {
			X int `json:"x"`
		} `json:"m_a"`
		R reentrantField `json:"r"`
		M map[string]int `json:"m"`
	}
	t.Setenv("REENTRANT_M_A_X", "1")
	t.Setenv("REENTRANT_R_VALUE", "v")
	reentrantLamenv = New()
	var v value
	assert.NoError(t, reentrantLamenv.Unmarshal(&v, []string{"REENTRANT"}))
	assert.Equal(t, 1, v.MA.X)
	assert.Equal(t, "v", v.R.N.Value)
	// The call made by reentrantField goes on with the variables not read yet,
	// so the map doesn't see REENTRANT_M_A_X, read by the field m_a before.
	assert.Empty(t, v.M)
}

func TestLamenv_UnmarshalFromUnmarshalerKeepsItsReads(t *testing.T) {
	type value struct {
		R reentrantField `json:"m_b"`
		M map[string]int `json:"m"`
	}
	t.Setenv("REENTRANT_M_A_X", "1")
	t.Setenv("REENTRANT_M_B_VALUE", "2")
	reentrantLamenv = New()
	var v value
	assert.NoError(t, reentrantLamenv.Unmarshal(&v, []string{"REENTRANT"}))
	assert.Equal(t, "2", v.R.N.Value)
	// The variable read by the call made by reentrantField is read for the call in progress too,
	// so the map doesn't read REENTRANT_M_B_VALUE again for a key b_value.
	assert.Equal(t, map[string]int{"a_x": 1}, v.M)
}

// reentrantMapField implements Unmarshaler by decoding a map with the Lamenv decoding the struct holding it.
type reentrantMapField struct {
	M map[string]int
}

func (r *reentrantMapField) UnmarshalEnv(parts []string) error {
	return reentrantLamenv.Unmarshal(&r.M, parts)
}

func TestLamenv_UnmarshalFromUnmarshalerSkipsTheReadsBeforeIt(t *testing.T) {
	type value struct {
		MA struct {
			X int `json:"x"`
		} `json:"m_a"`
		R reentrantMapField `json:"m"`
	}
	t.Setenv("REENTRANT_M_A_X", "1")
	t.Setenv("REENTRANT_M_B", "2")
	reentrantLamenv = New()
	var v value
	assert.NoError(t, reentrantLamenv.Unmarshal(&v, []string{"REENTRANT"}))
	assert.Equal(t, 1, v.MA.X)
	// The map decoded by the call made by reentrantMapField doesn't see REENTRANT_M_A_X, read by the field m_a before.
	assert.Equal(t, map[string]int{"b": 2}, v.R.M)
}

// reentrantText implements encoding.TextUnmarshaler by decoding the map REENTRANT_N, whatever its text,
// with the Lamenv decoding the struct holding it.
type reentrantText struct {
	M map[string]int
}

func (r *reentrantText) UnmarshalText([]byte) error {
	return reentrantLamenv.Unmarshal(&r.M, []string{"REENTRANT", "N"})
}

func TestLamenv_UnmarshalFromTextUnmarshaler(t *testing.T) {
	type value struct {
		NA struct {
			X int `json:"x"`
		} `json:"n_a"`
		T reentrantText `json:"t"`
	}
	t.Setenv("REENTRANT_N_A_X", "1")
	t.Setenv("REENTRANT_N_B", "2")
	t.Setenv("REENTRANT_T", "any")
	reentrantLamenv = New()
	var v value
	assert.NoError(t, reentrantLamenv.Unmarshal(&v, []string{"REENTRANT"}))
	assert.Equal(t, 1, v.NA.X)
	// Like a call made by a type implementing Unmarshaler, it goes on with the variables not read yet.
	assert.Equal(t, map[string]int{"b": 2}, v.T.M)
}

// copiedLamenv is the copy of reentrantLamenv that copyingMapField decodes its map with.
var copiedLamenv *Lamenv

// copyingMapField implements Unmarshaler by decoding a map with a copy of the Lamenv decoding the struct holding it,
// made during the call. It keeps the copy in copiedLamenv.
type copyingMapField struct {
	M map[string]int
}

func (c *copyingMapField) UnmarshalEnv(parts []string) error {
	copied := *reentrantLamenv
	copiedLamenv = &copied
	return copiedLamenv.Unmarshal(&c.M, parts)
}

func TestLamenv_UnmarshalFromUnmarshalerWithACopy(t *testing.T) {
	type value struct {
		MA struct {
			X int `json:"x"`
		} `json:"m_a"`
		C copyingMapField `json:"m"`
	}
	t.Setenv("COPY_M_A_X", "1")
	t.Setenv("COPY_M_B", "2")
	reentrantLamenv = New()
	var v value
	assert.NoError(t, reentrantLamenv.Unmarshal(&v, []string{"COPY"}))
	assert.Equal(t, 1, v.MA.X)
	// Unlike the same Lamenv (see TestLamenv_UnmarshalFromUnmarshalerSkipsTheReadsBeforeIt), a copy is another Lamenv,
	// even when it's made during the call: its map sees COPY_M_A_X, read by the field m_a before.
	assert.Equal(t, map[string]int{"a_x": 1, "b": 2}, v.C.M)
}

func TestLamenv_UnmarshalWithACopyKeptAfterTheCall(t *testing.T) {
	type value struct {
		C copyingMapField `json:"m"`
	}
	t.Setenv("COPY_M_A", "1")
	reentrantLamenv = New()
	var v value
	assert.NoError(t, reentrantLamenv.Unmarshal(&v, []string{"COPY"}))
	assert.Equal(t, map[string]int{"a": 1}, v.C.M)
	// Like a new Lamenv, the copy made during the call starts its next call with every variable set:
	// COPY_M_A, read during the call, and COPY_M_B, set after it.
	t.Setenv("COPY_M_B", "2")
	m := map[string]int{}
	assert.NoError(t, copiedLamenv.Unmarshal(&m, []string{"COPY", "M"}))
	assert.Equal(t, map[string]int{"a": 1, "b": 2}, m)
}

// savedLamenv is the copy of reentrantLamenv that savingField makes during the call.
var savedLamenv Lamenv

// savingField implements Unmarshaler by saving a copy of the Lamenv decoding the struct holding it in savedLamenv,
// without using it.
type savingField struct{}

func (s *savingField) UnmarshalEnv([]string) error {
	savedLamenv = *reentrantLamenv
	return nil
}

func TestLamenv_UnmarshalAfterPuttingBackACopy(t *testing.T) {
	type value struct {
		S savingField    `json:"s"`
		M map[string]int `json:"m"`
	}
	t.Setenv("RESTORE_M_A", "1")
	reentrantLamenv = New()
	var v value
	assert.NoError(t, reentrantLamenv.Unmarshal(&v, []string{"RESTORE"}))
	assert.Equal(t, map[string]int{"a": 1}, v.M)
	// A copy made during a call, put back into the Lamenv once the call has ended, doesn't bring the call back:
	// the next call starts with every variable set, RESTORE_M_A, read during the call, and RESTORE_M_B, set after it.
	*reentrantLamenv = savedLamenv
	t.Setenv("RESTORE_M_B", "2")
	m := map[string]int{}
	assert.NoError(t, reentrantLamenv.Unmarshal(&m, []string{"RESTORE", "M"}))
	assert.Equal(t, map[string]int{"a": 1, "b": 2}, m)
	// and it drops the list of the variables not read when it ends.
	assert.Nil(t, reentrantLamenv.env)
}

// panicField implements Unmarshaler by panicking.
type panicField struct{}

func (p *panicField) UnmarshalEnv([]string) error {
	panic("unmarshal panic")
}

func TestLamenv_UnmarshalAfterPanic(t *testing.T) {
	t.Setenv("PANIC_M_K", "1")
	l := New()
	assert.PanicsWithValue(t, "unmarshal panic", func() {
		var v struct {
			M map[string]int `json:"m"`
			P panicField     `json:"p"`
		}
		_ = l.Unmarshal(&v, []string{"PANIC"})
	})
	// The panic ended the call after the map read PANIC_M_K,
	// so the next call starts again with every variable as not read.
	m := map[string]int{}
	assert.NoError(t, l.Unmarshal(&m, []string{"PANIC", "M"}))
	assert.Equal(t, map[string]int{"k": 1}, m)
}
