package lamenv

import (
	"encoding/json"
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
