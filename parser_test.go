package lamenv

import (
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew(t *testing.T) {
	testSuites := []struct {
		title  string
		config interface{}
		result *ring
	}{
		{
			title:  "leaf",
			config: map[string]string{},
			result: &ring{
				kind:     deadLeaf,
				value:    "",
				children: nil,
			},
		},
		{
			title:  "leaf2",
			config: 3,
			result: &ring{
				kind:     leaf,
				value:    "",
				children: nil,
			},
		},
		{
			title:  "leaf 3",
			config: []string{"test"},
			result: &ring{
				kind:     leaf,
				value:    sliceIndex,
				children: nil,
			},
		},
		{
			title:  "leaf 4",
			config: [1]string{"test"},
			result: &ring{
				kind:     leaf,
				value:    sliceIndex,
				children: nil,
			},
		},
		{
			title:  "leaf 5",
			config: "test",
			result: &ring{
				kind:     leaf,
				value:    "",
				children: nil,
			},
		},
		{
			title: "tag with options and no name",
			config: struct {
				Port int `json:",omitempty"`
			}{},
			result: &ring{
				kind:  root,
				value: "",
				children: []*ring{
					{
						kind:     leaf,
						value:    "PORT",
						children: nil,
					},
				},
			},
		},
		{
			title: "struct with a single level",
			config: struct {
				Title       string
				Field       int
				MyMap       map[string]string `mapstructure:"my_map"`
				Slice       []string
				Array       [1]int
				MyInterface interface{}
			}{},
			result: &ring{
				kind:  root,
				value: "",
				children: []*ring{
					{
						kind:     leaf,
						value:    "TITLE",
						children: nil,
					},
					{
						kind:     leaf,
						value:    "FIELD",
						children: nil,
					},
					{
						kind:     deadLeaf,
						value:    "MY_MAP",
						children: nil,
					},
					{
						kind:     leaf,
						value:    "SLICE_" + sliceIndex,
						children: nil,
					},
					{
						kind:     leaf,
						value:    "ARRAY_" + sliceIndex,
						children: nil,
					},
					{
						kind:     deadLeaf,
						value:    "MYINTERFACE",
						children: nil,
					},
				},
			},
		},
		{
			title: "array of struct",
			config: []struct {
				Title       string
				Field       int
				MyMap       map[string]string `mapstructure:"my_map"`
				Slice       []string
				Array       [1]int
				MyInterface interface{} `yaml:"my_interface"`
			}{},
			result: &ring{
				kind:  root,
				value: sliceIndex,
				children: []*ring{
					{
						kind:     leaf,
						value:    "TITLE",
						children: nil,
					},
					{
						kind:     leaf,
						value:    "FIELD",
						children: nil,
					},
					{
						kind:     deadLeaf,
						value:    "MY_MAP",
						children: nil,
					},
					{
						kind:     leaf,
						value:    "SLICE_" + sliceIndex,
						children: nil,
					},
					{
						kind:     leaf,
						value:    "ARRAY_" + sliceIndex,
						children: nil,
					},
					{
						kind:     deadLeaf,
						value:    "MY_INTERFACE",
						children: nil,
					},
				},
			},
		},
		{
			title: "ignoring and squashing item in struct",
			config: struct {
				MyInterface interface{} `json:"-" yaml:"-"`
				Title       string      `yaml:",inline"`
				OtherTitle  string      `mapstructure:",inline"`
			}{},
			result: &ring{
				kind:  root,
				value: "",
				children: []*ring{
					{
						kind:     leaf,
						value:    "",
						children: nil,
					},
					{
						kind:     leaf,
						value:    "",
						children: nil,
					},
				},
			},
		},
		{
			title: "ignoring unexported field",
			config: struct {
				unexportedFieldTitle string
				ExportedField        uint64
			}{},
			result: &ring{
				kind:  root,
				value: "",
				children: []*ring{
					{
						kind:     leaf,
						value:    "EXPORTEDFIELD",
						children: nil,
					},
				},
			},
		},
		{
			title: "complexe struct",
			config: struct {
				A struct {
					B struct {
						C struct {
							Slice []struct {
								Array [1]struct {
									Leaf map[string]struct{}
								}
							}
						}
					}
				}
				A2 struct {
					Title string
				} `mapstructure:",squash"`
				A3 []struct {
					InnerNode int `yaml:"inner_node"`
				} `mapstructure:",squash"`
			}{},
			result: &ring{
				kind:  root,
				value: "",
				children: []*ring{
					{
						kind:  node,
						value: "A",
						children: []*ring{
							{
								kind:  node,
								value: "B",
								children: []*ring{
									{
										kind:  node,
										value: "C",
										children: []*ring{
											{
												kind:  node,
												value: "SLICE_" + sliceIndex,
												children: []*ring{
													{
														kind:  node,
														value: "ARRAY_" + sliceIndex,
														children: []*ring{
															{
																kind:     deadLeaf,
																value:    "LEAF",
																children: nil,
															},
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
					{
						kind:  nodeSquashed,
						value: "",
						children: []*ring{
							{
								kind:     leaf,
								value:    "TITLE",
								children: nil,
							},
						},
					},
					{
						kind:  nodeSquashed,
						value: sliceIndex,
						children: []*ring{
							{
								kind:     leaf,
								value:    "INNER_NODE",
								children: nil,
							},
						},
					},
				},
			},
		},
	}
	for _, test := range testSuites {
		t.Run(test.title, func(t *testing.T) {
			v := reflect.TypeOf(test.config)
			assert.Equal(t, test.result, newRing(v, defaultTagSupported))
		})
	}
}

func TestPathPossibility(t *testing.T) {
	testSuites := []struct {
		title  string
		r      *ring
		part   string
		result uint64
	}{
		{
			title: "simple ring",
			r: &ring{
				kind:     leaf,
				value:    "a",
				children: nil,
			},
			part:   "a",
			result: 1,
		},
		{
			title: "simple ring and not matched path",
			r: &ring{
				kind:     leaf,
				value:    "b",
				children: nil,
			},
			part:   "a",
			result: 0,
		},
		{
			title: "simple ring with a value to be aggregated",
			r: &ring{
				kind:     leaf,
				value:    "a_b",
				children: nil,
			},
			part:   "a_b",
			result: 1,
		},
		{
			title: "node squashed",
			r: &ring{
				kind:  nodeSquashed,
				value: "",
				children: []*ring{
					{
						kind:     leaf,
						value:    "a",
						children: nil,
					},
					{
						kind:  nodeSquashed,
						value: "",
						children: []*ring{
							{
								kind:     leaf,
								value:    "a",
								children: nil,
							},
						},
					},
				},
			},
			part:   "a",
			result: 2,
		},
		{
			title: "node squashed",
			r: &ring{
				kind:  nodeSquashed,
				value: "",
				children: []*ring{
					{
						kind:     leaf,
						value:    "a",
						children: nil,
					},
					{
						kind:  nodeSquashed,
						value: "",
						children: []*ring{
							{
								kind:     leaf,
								value:    "a",
								children: nil,
							},
						},
					},
				},
			},
			part:   "a",
			result: 2,
		},
		{
			title: "node squashed 2",
			r: &ring{
				kind:  node,
				value: "a",
				children: []*ring{
					{
						kind:     leaf,
						value:    "a",
						children: nil,
					},
					{
						kind:  nodeSquashed,
						value: sliceIndex,
						children: []*ring{
							{
								kind:     leaf,
								value:    "b",
								children: nil,
							},
						},
					},
				},
			},
			part:   "a_0_b",
			result: 1,
		},
		{
			title: "complex tree",
			r: &ring{
				kind:  node,
				value: "a_b",
				children: []*ring{
					{
						kind:  node,
						value: "b_c",
						children: []*ring{
							{
								kind:  nodeSquashed,
								value: "",
								children: []*ring{
									{
										kind:     leaf,
										value:    "c",
										children: nil,
									},
								},
							},
						},
					},
					{
						kind:  nodeSquashed,
						value: sliceIndex,
						children: []*ring{
							{
								kind:  node,
								value: "d",
								children: []*ring{
									{
										kind:     leaf,
										value:    "",
										children: nil,
									},
								},
							},
						},
					},
				},
			},
			part:   "a_b_b_c_c",
			result: 1,
		},
	}

	for _, test := range testSuites {
		t.Run(test.title, func(t *testing.T) {
			var r uint64
			pathPossibility(strings.Split(test.part, "_"), 0, test.r, &r)
			assert.Equal(t, test.result, r)
		})
	}
}

func TestPossiblePrefix(t *testing.T) {
	testSuites := []struct {
		title  string
		part   string
		value  string
		pos    int
		result []possiblePrefix
	}{
		{
			title:  "simple match",
			part:   "a",
			value:  "a",
			pos:    0,
			result: nil,
		},
		{
			title:  "no simple matching",
			part:   "b",
			value:  "a",
			pos:    0,
			result: nil,
		},
		{
			title: "recursive matching",
			part:  "a_b_c_b_c_a",
			value: "b_c",
			pos:   0,
			result: []possiblePrefix{
				{
					value:  "a",
					endPos: 2,
				},
				{
					value:  "a_b_c",
					endPos: 4,
				},
			},
		},
	}
	for _, test := range testSuites {
		t.Run(test.title, func(t *testing.T) {
			assert.Equal(t, test.result, findPrefixes(strings.Split(test.part, "_"), test.pos, test.value))
		})
	}
}

func TestGuessPrefixThroughSharedRings(t *testing.T) {
	// These rings are the ones newRing builds for 64 struct types, each with two inline pointers to the next one and a
	// field X, the last one having only a field Z. The rings of the two pointers share their children,
	// so 2^64 paths lead to the field Z.
	children := []*ring{{kind: leaf, value: "Z"}}
	for i := 0; i < 64; i++ {
		next := children
		children = []*ring{
			{kind: nodeSquashed, children: next},
			{kind: nodeSquashed, children: next},
			{kind: leaf, value: "X"},
		}
	}
	r := &ring{kind: root, children: children}
	// Before the fix, the search went through every path, and guessPrefix never returned.
	prefix, err := guessPrefix([]string{"K", "Y"}, r)
	require.NoError(t, err)
	assert.Empty(t, prefix)
	// The field Z is only reached through shared rings, and it is still found through several paths.
	_, err = guessPrefix([]string{"K", "Z"}, r)
	assert.EqualError(t, err, "too many possibilities available when choosing the key 'K'")
}

func TestGuessPrefix(t *testing.T) {
	testSuites := []struct {
		title  string
		r      *ring
		part   string
		result string
		err    string
	}{
		{
			title: "leaf",
			r: &ring{
				kind:     leaf,
				value:    "",
				children: nil,
			},
			part:   "a",
			result: "a",
		},
		{
			title: "leaf 2",
			r: &ring{
				kind:     leaf,
				value:    sliceIndex,
				children: nil,
			},
			part:   "a_0",
			result: "a",
		},
		{
			title: "leaf 3",
			r: &ring{
				kind:     leaf,
				value:    sliceIndex,
				children: nil,
			},
			part:   "a_b_c_d_0",
			result: "a_b_c_d",
		},
		{
			title: "leaf 4",
			r: &ring{
				kind:     leaf,
				value:    sliceIndex,
				children: nil,
			},
			part:   "a_b_0_0_0",
			result: "a_b_0_0",
		},
		{
			title: "node and leaf with the same value",
			r: &ring{
				kind: root,
				children: []*ring{
					{
						kind:  node,
						value: "a",
						children: []*ring{
							{
								kind:  leaf,
								value: "a",
							},
						},
					},
				},
			},
			part:   "k_a_a",
			result: "k",
		},
		{
			title: "several paths through leaves",
			r: &ring{
				kind: root,
				children: []*ring{
					{
						kind:  leaf,
						value: "b_x",
					},
					{
						kind:  leaf,
						value: "x",
					},
				},
			},
			// it can be the field b_x of the key "a", or the field x of the key "a_b".
			part: "a_b_x",
			err:  "too many possibilities available when choosing the key 'a_b'",
		},
		{
			title: "several paths through a node",
			r: &ring{
				kind: root,
				children: []*ring{
					{
						kind:  leaf,
						value: "x",
					},
					{
						kind:  node,
						value: "b",
						children: []*ring{
							{
								kind:  leaf,
								value: "x",
							},
						},
					},
				},
			},
			// it can be the field x of the key "a_b", or the field b.x of the key "a".
			part: "a_b_x",
			err:  "too many possibilities available when choosing the key 'a'",
		},
		{
			title: "several paths through a map",
			r: &ring{
				kind: root,
				children: []*ring{
					{
						kind:  deadLeaf,
						value: "m",
					},
				},
			},
			// it can be the key "m_x" of the map m for the key "a", or the key "x" of the map m for the key "a_m".
			part: "a_m_m_x",
			err:  "too many possibilities available when choosing the key 'a_m'",
		},
		{
			title: "one path through a map",
			r: &ring{
				kind: root,
				children: []*ring{
					{
						kind:  deadLeaf,
						value: "m",
					},
				},
			},
			// it can only be the key "x" of the map m for the key "a".
			part:   "a_m_x",
			result: "a",
		},
		{
			title: "no path",
			r: &ring{
				kind: root,
				children: []*ring{
					{
						kind:  node,
						value: "a",
						children: []*ring{
							{
								kind:  leaf,
								value: "x",
							},
						},
					},
					{
						kind:  leaf,
						value: "b",
					},
					{
						kind:  deadLeaf,
						value: "m",
					},
				},
			},
			// a has no field y, b is not at the end, and nothing comes after m: the variable matches no key.
			part:   "k_a_y_b_m",
			result: "",
		},
		{
			title: "path found before a leaf and a map named like a part of the key",
			r: &ring{
				kind: root,
				children: []*ring{
					{
						kind:  node,
						value: "a",
						children: []*ring{
							{
								kind:  leaf,
								value: "m",
							},
						},
					},
					{
						kind:  leaf,
						value: "x",
					},
					{
						kind:  deadLeaf,
						value: "m",
					},
				},
			},
			// only the key "k_x" has a path (a.m): x is not at the end, and nothing comes after m.
			part:   "k_x_a_m",
			result: "k_x",
		},
		{
			title: "node named with several parts",
			r: &ring{
				kind: root,
				children: []*ring{
					{
						kind:  node,
						value: "a_b",
						children: []*ring{
							{
								kind:  leaf,
								value: "x",
							},
						},
					},
				},
			},
			// it can only be the field a_b.x for the key "k".
			part:   "k_a_b_x",
			result: "k",
		},
		{
			title: "several paths through the same node",
			r: &ring{
				kind: root,
				children: []*ring{
					{
						kind:  node,
						value: "a",
						children: []*ring{
							{
								kind:  deadLeaf,
								value: "m",
							},
						},
					},
				},
			},
			// it can be the key "a_m_x" of a.m for the key "k", or the key "x" of a.m for the key "k_a_m".
			part: "k_a_m_a_m_x",
			err:  "too many possibilities available when choosing the key 'k_a_m'",
		},
		{
			title: "several paths, the one through a node found first",
			r: &ring{
				kind: root,
				children: []*ring{
					{
						kind:  node,
						value: "b",
						children: []*ring{
							{
								kind:  leaf,
								value: "x",
							},
						},
					},
					{
						kind:  leaf,
						value: "x",
					},
				},
			},
			// it can be the field b.x for the key "a", or the field x for the key "a_b".
			part: "a_b_x",
			err:  "too many possibilities available when choosing the key 'a_b'",
		},
		{
			title: "map named with several parts and nothing after it",
			r: &ring{
				kind: root,
				children: []*ring{
					{
						kind:  deadLeaf,
						value: "m_x",
					},
				},
			},
			// nothing comes after the map m_x: the variable matches no key.
			part:   "k_m_x",
			result: "",
		},
	}
	for _, test := range testSuites {
		t.Run(test.title, func(t *testing.T) {
			prefix, err := guessPrefix(strings.Split(test.part, "_"), test.r)
			if test.err != "" {
				assert.EqualError(t, err, test.err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.result, prefix)
		})
	}
}

func TestGuessPrefixWithSliceIndex(t *testing.T) {
	type elem struct {
		X int `json:"x"`
	}
	type slice struct {
		L []elem `json:"l"`
	}
	type sliceAndField struct {
		X int    `json:"x"`
		L []elem `json:"l"`
	}
	testSuites := []struct {
		title  string
		config interface{}
		part   string
		result string
		err    string
	}{
		{
			title:  "index 0",
			config: slice{},
			part:   "K_L_0_X",
			result: "K",
		},
		{
			title:  "index other than 0",
			config: slice{},
			part:   "K_L_1_X",
			result: "K",
		},
		{
			title:  "index with several digits",
			config: slice{},
			part:   "K_L_12_X",
			result: "K",
		},
		{
			title:  "not an index",
			config: slice{},
			part:   "K_L_A_X",
			result: "",
		},
		{
			title:  "index written differently than the decoder does",
			config: slice{},
			part:   "K_L_01_X",
			result: "",
		},
		{
			title:  "index written with a plus sign",
			config: slice{},
			part:   "K_L_+1_X",
			result: "",
		},
		{
			title:  "zero written with a minus sign",
			config: slice{},
			part:   "K_L_-0_X",
			result: "",
		},
		{
			title:  "index other than 0 followed by a field of the value",
			config: sliceAndField{},
			// it can be the field X of the key "K_L_1", or the field X of the second element of L for the key "K".
			part: "K_L_1_X",
			err:  "too many possibilities available when choosing the key 'K'",
		},
		{
			title:  "slice of native type",
			config: []int{},
			part:   "K_3",
			result: "K",
		},
		{
			title:  "negative index",
			config: slice{},
			part:   "K_L_-1_X",
			result: "",
		},
		{
			title:  "index too large for an int",
			config: slice{},
			// the smallest index too large for an int64, which still fits in a uint64.
			part:   "K_L_9223372036854775808_X",
			result: "",
		},
		{
			title:  "part spelled like the token",
			config: slice{},
			part:   "K_L_" + sliceIndex + "_X",
			result: "",
		},
		{
			title: "slice and a field named like one of its elements",
			config: struct {
				L  []int `json:"l"`
				L1 int   `json:"l_1"`
			}{},
			// it can be the field l_1, or the second element of l, both for the key "K".
			part: "K_L_1",
			err:  "too many possibilities available when choosing the key 'K'",
		},
		{
			title:  "slice of native type followed by another part",
			config: []string{},
			part:   "API_2_URL",
			result: "",
		},
		{
			title:  "slice of native type, index 0 followed by another part",
			config: []string{},
			part:   "API_0_URL",
			result: "",
		},
		{
			title:  "slice of slices of native type",
			config: [][]int{},
			part:   "K_0_1",
			result: "K",
		},
		{
			title: "field named *",
			config: struct {
				Star int `json:"*"`
			}{},
			part:   "K_*",
			result: "K",
		},
		{
			title: "field named * and an index",
			config: struct {
				Star int `json:"*"`
			}{},
			part:   "K_0",
			result: "",
		},
		{
			title: "field named index",
			config: struct {
				Index int `json:"index"`
			}{},
			part:   "K_INDEX",
			result: "K",
		},
		{
			title: "field named index and an index",
			config: struct {
				Index int `json:"index"`
			}{},
			part:   "K_0",
			result: "",
		},
	}
	for _, test := range testSuites {
		t.Run(test.title, func(t *testing.T) {
			r := newRing(reflect.TypeOf(test.config), defaultTagSupported)
			prefix, err := guessPrefix(strings.Split(test.part, "_"), r)
			if test.err != "" {
				assert.EqualError(t, err, test.err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.result, prefix)
		})
	}
}
