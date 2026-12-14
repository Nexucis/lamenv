package lamenv

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
	*s = dummyString(strings.ReplaceAll(string(text), "foo", "bar"))
	return nil
}

func (s *dummyString) MarshalText() ([]byte, error) {
	return []byte(strings.ReplaceAll(string(*s), "bar", "foo")), nil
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

// proxyWithUndecodedInline has an inline field of a kind that decode doesn't decode, so it reads no variable.
type proxyWithUndecodedInline struct {
	Any any    `json:"any,inline"`
	URL string `json:"url"`
}

// proxyWithInlineArray has an inline array, read from the variables named after the struct and an index.
type proxyWithInlineArray struct {
	Parts [2]int `json:"parts,inline"`
	B     int    `json:"b"`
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
				t.Setenv(k, v)
			}
			c := &finalStruct{}
			assert.NoError(t, json.Unmarshal([]byte(test.jason), c))
			assert.NoError(t, Unmarshal(c, []string{}))
			assert.Equal(t, test.result, *c)
		})
	}

}

// mutualA and mutualB reference each other.
type mutualA struct {
	B *mutualB `json:"b"`
	X int      `json:"x"`
}

type mutualB struct {
	A *mutualA `json:"a"`
	Y int      `json:"y"`
}

// inlineOuter and inlineInner are inlined into each other.
type inlineOuter struct {
	In *inlineInner `json:",inline"`
	X  string       `json:"x"`
}

type inlineInner struct {
	Up   *inlineOuter   `json:",inline"`
	Kids []*inlineInner `json:"kids"`
}

// ShadowedParent is inlined into shadowingNode, which has a field with the same name.
// It is exported, since an embedded field is only decoded if its type is exported.
type ShadowedParent struct {
	Parent *shadowingNode `json:"parent"`
}

type shadowingNode struct {
	ShadowedParent `json:",inline"`
	Parent         *shadowingNode `json:"parent"`
	Name           string         `json:"name"`
}

// OmittedShadowedParent and omittingShadowingNode are like ShadowedParent and shadowingNode,
// with the omitempty option on their fields Parent.
type OmittedShadowedParent struct {
	Parent *omittingShadowingNode `json:"parent,omitempty"`
}

type omittingShadowingNode struct {
	OmittedShadowedParent `json:",inline"`
	Parent                *omittingShadowingNode `json:"parent,omitempty"`
	Name                  string                 `json:"name"`
}

// aliasRoot, aliasMiddle and aliasFork are inlined into each other, so that the struct types inlined
// before the fields of aliasFork fill a slice up to its capacity.
// The field Y of aliasLoop can be read through the fields L and O.B.L of aliasFork.
type aliasRoot struct {
	M *aliasMiddle `json:",inline"`
}

type aliasMiddle struct {
	F *aliasFork `json:",inline"`
}

type aliasFork struct {
	L *aliasLoop  `json:",inline"`
	O *aliasOther `json:",inline"`
}

type aliasLoop struct {
	B *aliasBack `json:",inline"`
	Y int        `json:"y"`
}

type aliasOther struct {
	B *aliasBack `json:",inline"`
}

type aliasBack struct {
	L *aliasLoop `json:",inline"`
	Z int        `json:"z"`
}

// nodeName implements encoding.TextUnmarshaler. Inlined into a struct, it reads the variable named after the struct.
type nodeName struct {
	Value string
}

func (n *nodeName) UnmarshalText(text []byte) error {
	n.Value = string(text)
	return nil
}

// crossInlineA and crossInlineB are inlined into each other, crossInlineB through the struct crossInlineWrapper.
// Only crossInlineB reads the variable named after it, through its inline field Name.
type crossInlineA struct {
	Parent  *crossInlineB      `json:"parent"`
	Wrapper crossInlineWrapper `json:",inline"`
}

type crossInlineWrapper struct {
	In *crossInlineB `json:",inline"`
}

type crossInlineB struct {
	Back *crossInlineA `json:",inline"`
	Name nodeName      `json:"name,inline"`
}

// inheritingPerson reads the variable named after it through its inline field Base, which holds its parent.
type inheritingPerson struct {
	Base *personBase `json:"base,inline"`
}

type personBase struct {
	Name   nodeName          `json:"name,inline"`
	Parent *inheritingPerson `json:"parent"`
}

// nodeLabel implements Unmarshaler. Inlined into a struct, it reads the variable named after the struct.
type nodeLabel struct {
	Value string
}

func (n *nodeLabel) UnmarshalEnv(parts []string) error {
	n.Value = os.Getenv(buildEnvVariable(parts))
	return nil
}

// textNode implements encoding.TextUnmarshaler and points to itself.
// Through textNodePointer, a named pointer type without method, it is decoded field by field.
type textNode struct {
	Value string    `json:"value"`
	Next  *textNode `json:"next"`
}

func (n *textNode) UnmarshalText(text []byte) error {
	n.Value = "text:" + string(text)
	return nil
}

// textNodePointer is a pointer to textNode, but it has no method itself.
type textNodePointer *textNode

// labelNode implements Unmarshaler and points to itself.
// Through labelNodePointer, a named pointer type without method, it is decoded field by field.
type labelNode struct {
	Value string     `json:"value"`
	Next  *labelNode `json:"next"`
}

func (n *labelNode) UnmarshalEnv(parts []string) error {
	n.Value = "env:" + os.Getenv(buildEnvVariable(parts))
	return nil
}

// labelNodePointer is a pointer to labelNode, but it has no method itself.
type labelNodePointer *labelNode

// claimedNode reads the variable named after it through its inline field Name.
// Its fields Label, Next and Alias have the same name, given by different tags, so they lead to the same prefix.
type claimedNode struct {
	Name  nodeName          `json:"name,inline"`
	Label string            `json:"next"`
	Next  *claimedNode      `yaml:"next"`
	Alias *claimedNodeAlias `mapstructure:"next"`
}

// claimedNodeAlias only reads the variable named after it through its inline field Node.
type claimedNodeAlias struct {
	Node claimedNode `json:",inline"`
}

// claimingNode is like claimedNode without the field Label, so its field Next reads the variable first.
type claimingNode struct {
	Name  nodeName           `json:"name,inline"`
	Next  *claimingNode      `yaml:"next"`
	Alias *claimingNodeAlias `mapstructure:"next"`
}

type claimingNodeAlias struct {
	Node claimingNode `json:",inline"`
}

// relabeledNode is like claimedNode without the field Next, so its field Alias reads the variable after Label.
// The variables of its field Z, of type interface{}, find a key of its map Children without being read.
type relabeledNode struct {
	Name     nodeName                      `json:"name,inline"`
	Label    string                        `json:"next"`
	Alias    *relabeledNodeAlias           `yaml:"next"`
	Z        any                           `json:"z"`
	Children map[string]relabeledNodeAlias `json:"children"`
}

type relabeledNodeAlias struct {
	Node relabeledNode `json:",inline"`
}

func TestUnmarshalRecursiveType(t *testing.T) {
	type node struct {
		Value string `json:"value"`
		Next  *node  `json:"next"`
	}
	type InlineNode struct {
		*InlineNode `json:",inline"`
		Value       string `json:"value"`
	}
	type tree struct {
		Value string `json:"value"`
		Left  *tree  `json:"left"`
		Right *tree  `json:"right"`
	}
	type sliceNode struct {
		Value    string      `json:"value"`
		Children []sliceNode `json:"children"`
	}
	type entry struct {
		Entry *mutualA `json:"entry"`
	}
	// the name of the field AA starts with the name of the field A,
	// so a variable crossing the cycle n times can be split in a number of ways growing exponentially with n.
	type concatNode struct {
		A  *concatNode `json:"a"`
		AA *concatNode `json:"a_a"`
		X  int         `json:"x"`
	}
	// chainOfA returns a concatNode with n nested values through the field A.
	chainOfA := func(n int) *concatNode {
		c := &concatNode{}
		for range n {
			c = &concatNode{A: c}
		}
		return c
	}
	type point struct {
		X int `json:"x"`
		Y int `json:"y"`
	}
	type segment struct {
		From point `json:"from"`
		To   point `json:"to"`
	}
	type inlineWrapper struct {
		O *inlineOuter `json:"o"`
	}
	type mapNode struct {
		Value string             `json:"value"`
		Z     any                `json:"z"`
		M     map[string]mapNode `json:"m"`
	}
	// mapAndField leads to the same prefix through the field M with the key "k", and through the field M_K.
	type mapAndField struct {
		M     map[string]mapAndField `json:"m"`
		MK    *mapAndField           `json:"m_k"`
		Value string                 `json:"value"`
		Z     any                    `json:"z"`
	}
	// dupNode has two fields with the same name, given by different tags.
	type dupNode struct {
		A1 *dupNode `json:"a"`
		A2 *dupNode `yaml:"a"`
		X  int      `json:"x"`
	}
	// fieldAndSlice leads to the same prefix through the field L_0, and through the first element of the field L.
	type fieldAndSlice struct {
		L0 *fieldAndSlice   `json:"l_0"`
		L  []*fieldAndSlice `json:"l"`
		Z  any              `json:"z"`
	}
	// selfPointer can only point to itself.
	type selfPointer *selfPointer
	// selfSlice can only contain itself.
	type selfSlice []selfSlice
	// selfPointerSlice can only contain pointers to itself.
	type selfPointerSlice []*selfPointerSlice
	// selfPointerPointerSlice can only contain pointers to pointers to itself.
	type selfPointerPointerSlice []**selfPointerPointerSlice
	// namedTree reads the variable named after it through its inline field Name.
	type namedTree struct {
		Name     nodeName    `json:"name,inline"`
		Children []namedTree `json:"children"`
	}
	// namedPerson reads the variable named after it through its inline field Name.
	type namedPerson struct {
		Name   nodeName     `json:"name,inline"`
		Parent *namedPerson `json:"parent"`
	}
	// labeledPerson reads the variable named after it through its inline field Label, implementing Unmarshaler.
	type labeledPerson struct {
		Label  nodeLabel      `json:"label,inline"`
		Parent *labeledPerson `json:"parent"`
	}
	// valuedPerson reads the variable named after it through its inline field Value, holding a single value.
	type valuedPerson struct {
		Value  string        `json:"value,inline"`
		Parent *valuedPerson `json:"parent"`
	}
	// basedPerson reads the variable named after it through the inline field Name of its inline field Base.
	type namedBase struct {
		Name nodeName `json:"name,inline"`
	}
	type basedPerson struct {
		Base   *namedBase   `json:"base,inline"`
		Parent *basedPerson `json:"parent"`
	}
	// hiddenPerson has inline fields that would read the variable named after it, but they are not decoded:
	// namedBase isn't exported, Ignored is ignored, and nothing is decoded into a field of type interface{}.
	type hiddenPerson struct {
		namedBase `mapstructure:",squash"`
		Ignored   nodeName      `mapstructure:"-,squash"`
		Any       any           `json:"any,inline"`
		Parent    *hiddenPerson `json:"parent"`
	}
	// namedPointer is a pointer to a type implementing encoding.TextUnmarshaler, but it has no method itself.
	type namedPointer *nodeName
	// pointedPerson has an inline field that doesn't read the variable named after it: Name isn't decoded as text.
	type pointedPerson struct {
		Name   namedPointer   `json:"name,inline"`
		Parent *pointedPerson `json:"parent"`
	}
	// textHolder and labelHolder hold a type implementing an interface through a named pointer type.
	type textHolder struct {
		Node textNodePointer `json:"node"`
	}
	type labelHolder struct {
		Node labelNodePointer `json:"node"`
	}
	// InlineParent is inlined into itself.
	type InlineParent struct {
		*InlineParent `json:",inline"`
		Parent        *InlineParent `json:"parent"`
	}

	testSuites := []struct {
		title  string
		config any
		env    map[string]string
		result any
		err    string
	}{
		{
			title:  "pointer to the same type without any environment variable",
			config: &node{},
			result: &node{},
		},
		{
			title:  "pointer to the same type",
			config: &node{},
			env: map[string]string{
				"REC_VALUE":      "a",
				"REC_NEXT_VALUE": "b",
			},
			result: &node{Value: "a", Next: &node{Value: "b"}},
		},
		{
			title:  "variable named after a pointer to the same type",
			config: &node{},
			env: map[string]string{
				// node has no inline field, so it only reads the variables starting with its prefix followed by an underscore.
				"REC_NEXT": "a",
			},
			result: &node{},
		},
		{
			title:  "variable named after a pointer to the same type reading it through an inline field",
			config: &namedPerson{},
			env: map[string]string{
				"REC":        "alice",
				"REC_PARENT": "bob",
			},
			result: &namedPerson{Name: nodeName{Value: "alice"}, Parent: &namedPerson{Name: nodeName{Value: "bob"}}},
		},
		{
			title:  "variable named after a pointer to the same type reading it through an inline Unmarshaler",
			config: &labeledPerson{},
			env: map[string]string{
				"REC_PARENT": "bob",
			},
			result: &labeledPerson{Parent: &labeledPerson{Label: nodeLabel{Value: "bob"}}},
		},
		{
			title:  "variable named after a pointer to the same type reading it through an inline single value",
			config: &valuedPerson{},
			env: map[string]string{
				"REC_PARENT": "bob",
			},
			result: &valuedPerson{Parent: &valuedPerson{Value: "bob"}},
		},
		{
			title:  "variable named after a pointer to the same type reading it through an inline struct",
			config: &basedPerson{},
			env: map[string]string{
				"REC_PARENT": "bob",
			},
			result: &basedPerson{Base: &namedBase{}, Parent: &basedPerson{Base: &namedBase{Name: nodeName{Value: "bob"}}}},
		},
		{
			title:  "variable named after a pointer to the same type with inline fields not reading it",
			config: &hiddenPerson{},
			env: map[string]string{
				"REC_PARENT": "bob",
			},
			result: &hiddenPerson{},
		},
		{
			title:  "variable named after a pointer to the same type with an inline field of a named pointer type",
			config: &pointedPerson{},
			env: map[string]string{
				"REC_PARENT": "bob",
			},
			result: &pointedPerson{Name: &nodeName{}},
		},
		{
			title:  "pointer to the same type implementing encoding.TextUnmarshaler, decoded through a named pointer type",
			config: &textHolder{},
			env: map[string]string{
				"REC_NODE_VALUE": "a",
				"REC_NODE_NEXT":  "b",
			},
			// the field Next is decoded with the method UnmarshalText, which can't recurse.
			result: &textHolder{Node: &textNode{Value: "a", Next: &textNode{Value: "text:b"}}},
		},
		{
			title:  "pointer to the same type implementing Unmarshaler, decoded through a named pointer type",
			config: &labelHolder{},
			env: map[string]string{
				"REC_NODE_VALUE": "a",
				"REC_NODE_NEXT":  "b",
			},
			// the field Next is decoded with the method UnmarshalEnv, which can't recurse.
			result: &labelHolder{Node: &labelNode{Value: "a", Next: &labelNode{Value: "env:b"}}},
		},
		{
			title:  "variable named after a pointer to a type inlined into a type being decoded with the same prefix",
			config: &crossInlineA{},
			env: map[string]string{
				// crossInlineB reads it through Parent. Parent.Back doesn't read it: its field Wrapper.In would read it,
				// but crossInlineB is already being decoded with the same prefix.
				"REC_PARENT": "bob",
			},
			result: &crossInlineA{
				Parent:  &crossInlineB{Name: nodeName{Value: "bob"}},
				Wrapper: crossInlineWrapper{In: &crossInlineB{}},
			},
		},
		{
			title:  "variable named after a pointer to the same type held by an inline struct",
			config: &inheritingPerson{},
			env: map[string]string{
				"REC": "alice",
				// personBase is being decoded with a shorter prefix, so the inline field Base of the parent reads it.
				"REC_PARENT": "bob",
			},
			result: &inheritingPerson{Base: &personBase{
				Name:   nodeName{Value: "alice"},
				Parent: &inheritingPerson{Base: &personBase{Name: nodeName{Value: "bob"}}},
			}},
		},
		{
			title:  "variable named after a pointer to a type inlined into itself",
			config: &InlineParent{},
			env: map[string]string{
				// looking for an inline field reading the variable stops on the type inlined into itself.
				"REC_PARENT": "bob",
			},
			result: &InlineParent{},
		},
		{
			title:  "variable named after a pointer to the same type and variables starting with its prefix",
			config: &node{},
			env: map[string]string{
				// node doesn't read REC_NEXT, but it reads REC_NEXT_VALUE.
				"REC_NEXT":       "enabled",
				"REC_NEXT_VALUE": "b",
			},
			result: &node{Next: &node{Value: "b"}},
		},
		{
			title:  "variable containing the prefix of a pointer to the same type",
			config: &node{},
			env: map[string]string{
				"XREC_NEXT_VALUE": "a",
			},
			result: &node{},
		},
		{
			title: "map of a type pointing to itself",
			config: &struct {
				Nodes map[string]node `json:"nodes"`
			}{},
			env: map[string]string{
				"REC_NODES_A_VALUE":        "a",
				"REC_NODES_B_NEXT_UNKNOWN": "b",
			},
			result: &struct {
				Nodes map[string]node `json:"nodes"`
			}{
				Nodes: map[string]node{"a": {Value: "a"}},
			},
		},
		{
			title:  "inline pointer to the same type",
			config: &InlineNode{},
			env: map[string]string{
				"REC_VALUE": "a",
			},
			result: &InlineNode{Value: "a"},
		},
		{
			title: "map of a type inlined into itself",
			config: &struct {
				Nodes map[string]InlineNode `json:"nodes"`
			}{},
			env: map[string]string{
				"REC_NODES_A_VALUE": "a",
			},
			result: &struct {
				Nodes map[string]InlineNode `json:"nodes"`
			}{
				Nodes: map[string]InlineNode{"a": {Value: "a"}},
			},
		},
		{
			title:  "several pointers to the same type",
			config: &tree{},
			env: map[string]string{
				"REC_LEFT_VALUE": "l",
			},
			result: &tree{Left: &tree{Value: "l"}},
		},
		{
			title:  "pointer to another type pointing back without any environment variable",
			config: &mutualA{},
			// the pointer to another type is initialized, but not the pointer back to the first type.
			result: &mutualA{B: &mutualB{}},
		},
		{
			title:  "pointer to another type pointing back",
			config: &mutualA{},
			env: map[string]string{
				"REC_B_A_B_A_X": "7",
			},
			result: &mutualA{B: &mutualB{A: &mutualA{B: &mutualB{A: &mutualA{X: 7}}}}},
		},
		{
			title:  "slice of the same type",
			config: &sliceNode{},
			env: map[string]string{
				"REC_VALUE":                       "a",
				"REC_CHILDREN_0_VALUE":            "b",
				"REC_CHILDREN_0_CHILDREN_0_VALUE": "c",
				"REC_CHILDREN_0_CHILDREN_1_VALUE": "d",
				"REC_CHILDREN_1_VALUE":            "e",
			},
			result: &sliceNode{
				Value: "a",
				Children: []sliceNode{
					{Value: "b", Children: []sliceNode{{Value: "c"}, {Value: "d"}}},
					{Value: "e"},
				},
			},
		},
		{
			title:  "slice of the same type reading the variables named after its elements",
			config: &namedTree{},
			env: map[string]string{
				"REC":                       "root",
				"REC_CHILDREN_0":            "alice",
				"REC_CHILDREN_1":            "bob",
				"REC_CHILDREN_1_CHILDREN_0": "carol",
			},
			result: &namedTree{
				Name: nodeName{Value: "root"},
				Children: []namedTree{
					{Name: nodeName{Value: "alice"}},
					{Name: nodeName{Value: "bob"}, Children: []namedTree{{Name: nodeName{Value: "carol"}}}},
				},
			},
		},
		{
			title: "map of a type pointing to another type pointing back",
			config: &struct {
				M map[string]entry `json:"m"`
			}{},
			env: map[string]string{
				// the field X can only be reached through the pointer back to mutualA.
				"REC_M_K_ENTRY_B_A_X": "7",
			},
			result: &struct {
				M map[string]entry `json:"m"`
			}{
				M: map[string]entry{"k": {Entry: &mutualA{B: &mutualB{A: &mutualA{X: 7}}}}},
			},
		},
		{
			title: "map with a variable crossing a cycle many times",
			config: &struct {
				M map[string]concatNode `json:"m"`
			}{},
			env: map[string]string{
				"REC_M_K_" + strings.Repeat("A_", 60) + "UNKNOWN": "1",
			},
			result: &struct {
				M map[string]concatNode `json:"m"`
			}{
				M: map[string]concatNode{},
			},
		},
		{
			title:  "several fields leading to the same prefix",
			config: &concatNode{},
			env: map[string]string{
				// it can be the field X of the field A of the field A, or the field X of the field A_A.
				"REC_A_A_X": "1",
			},
			err: "the environment variables starting with REC_A_A can be read through several fields of lamenv.concatNode: 'A.A' and 'AA'",
		},
		{
			title: "several fields leading to the same prefix in a nested value",
			config: &struct {
				C *concatNode `json:"c"`
			}{},
			env: map[string]string{
				"REC_C_A_A_X": "1",
			},
			// the fields are given from the outermost value of the type.
			err: "the environment variables starting with REC_C_A_A can be read through several fields of lamenv.concatNode: 'A.A' and 'AA'",
		},
		{
			title:  "several fields leading to the same prefix after crossing the cycle many times",
			config: &concatNode{},
			env: map[string]string{
				"REC_" + strings.Repeat("A_", 60) + "X": "1",
			},
			err: "the environment variables starting with REC_" + strings.Repeat("A_", 59) + "A " +
				"can be read through several fields of lamenv.concatNode: " +
				"'" + strings.Repeat("A.", 59) + "A' and '" + strings.Repeat("A.", 58) + "AA'",
		},
		{
			title:  "fields with the same name",
			config: &dupNode{},
			env: map[string]string{
				"REC_A_X": "1",
			},
			err: "the environment variables starting with REC_A can be read through several fields of lamenv.dupNode: 'A1' and 'A2'",
		},
		{
			title:  "fields with the same name after crossing the cycle many times",
			config: &dupNode{},
			env: map[string]string{
				// Before the fix, the prefixes were decoded through both fields, so 2^40 times for the last one.
				"REC_" + strings.Repeat("A_", 40) + "X": "1",
			},
			err: "the environment variables starting with REC_" + strings.Repeat("A_", 39) + "A " +
				"can be read through several fields of lamenv.dupNode: " +
				"'" + strings.Repeat("A1.", 39) + "A1' and '" + strings.Repeat("A1.", 39) + "A2'",
		},
		{
			title:  "inlined field with the same name as another field",
			config: &shadowingNode{},
			env: map[string]string{
				"REC_PARENT_NAME": "a",
			},
			err: "the environment variables starting with REC_PARENT can be read through several fields of lamenv.shadowingNode: " +
				"'ShadowedParent.Parent' and 'Parent'",
		},
		{
			title:  "inlined field with the same name as another field, with the omitempty option",
			config: &omittingShadowingNode{},
			env: map[string]string{
				// Before, the value was decoded through both fields, since the omitempty option stopped the recursion.
				"REC_PARENT_NAME": "a",
			},
			err: "the environment variables starting with REC_PARENT can be read through several fields of lamenv.omittingShadowingNode: " +
				"'OmittedShadowedParent.Parent' and 'Parent'",
		},
		{
			title:  "inlined field with the same name as another field after crossing the cycle many times",
			config: &shadowingNode{},
			env: map[string]string{
				"REC_" + strings.Repeat("PARENT_", 40) + "NAME": "a",
			},
			err: "the environment variables starting with REC_" + strings.Repeat("PARENT_", 39) + "PARENT " +
				"can be read through several fields of lamenv.shadowingNode: " +
				"'" + strings.Repeat("ShadowedParent.Parent.", 39) + "ShadowedParent.Parent' and " +
				"'" + strings.Repeat("ShadowedParent.Parent.", 39) + "Parent'",
		},
		{
			title:  "several fields leading to the same prefix without reading any variable",
			config: &concatNode{},
			env: map[string]string{
				"REC_" + strings.Repeat("A_", 60) + "UNKNOWN": "1",
			},
			// each prefix is only decoded through the field A, which comes first.
			result: chainOfA(60),
		},
		{
			title:  "variable named after a pointer only read by an inline field of a type decoded with this prefix through another field",
			config: &claimedNodeAlias{},
			env: map[string]string{
				"REC": "root",
				// Label reads it, then Next reads it again through its field Name, so without reading a new variable.
				// Alias would only read it through its field Node, which isn't decoded: the prefix is decoded through Next.
				"REC_NEXT": "next",
			},
			result: &claimedNodeAlias{Node: claimedNode{
				Name:  nodeName{Value: "root"},
				Label: "next",
				Next:  &claimedNode{Name: nodeName{Value: "next"}},
			}},
		},
		{
			title:  "variable named after a pointer only read by an inline field of a type reading it with this prefix through another field",
			config: &claimingNodeAlias{},
			env: map[string]string{
				"REC": "root",
				// Next reads it first. Alias can read it through its field Node, which is decoded to return the error.
				"REC_NEXT": "next",
			},
			err: "the environment variables starting with REC_NEXT can be read through several fields of lamenv.claimingNode: " +
				"'Next' and 'Alias.Node'",
		},
		{
			title:  "variable named after a pointer only read by an inline field, in the value of a map key decoded twice",
			config: &relabeledNodeAlias{},
			env: map[string]string{
				// Label reads it, then Alias reads it again through its field Node: the prefix is decoded through Alias.Node,
				// each time the key "k" is decoded.
				"REC_CHILDREN_K_NEXT": "next",
				// They can only be the field Z of the key "k", but nothing is read for a field of type interface{}.
				// So if the key "k" is decoded for each variable, it is decoded again after REC_CHILDREN_K_NEXT was read,
				// whatever the order of the variables.
				"REC_CHILDREN_K_Z_X": "1",
				"REC_CHILDREN_K_Z_Y": "1",
			},
			result: &relabeledNodeAlias{Node: relabeledNode{Children: map[string]relabeledNodeAlias{
				"k": {Node: relabeledNode{
					Label: "next",
					Alias: &relabeledNodeAlias{Node: relabeledNode{
						Name:     nodeName{Value: "next"},
						Children: map[string]relabeledNodeAlias{},
					}},
					Children: map[string]relabeledNodeAlias{},
				}},
			}}},
		},
		{
			title: "map of types inlined into each other",
			config: &struct {
				M map[string]inlineWrapper `json:"m"`
			}{},
			env: map[string]string{
				// the field X of inlineOuter, inlined into the first element of the field Kids of inlineInner.
				"REC_M_K_O_KIDS_0_X": "v",
			},
			result: &struct {
				M map[string]inlineWrapper `json:"m"`
			}{
				M: map[string]inlineWrapper{
					"k": {O: &inlineOuter{In: &inlineInner{Kids: []*inlineInner{{Up: &inlineOuter{X: "v"}}}}}},
				},
			},
		},
		{
			title: "map of types inlined into each other with nested elements",
			config: &struct {
				M map[string]inlineWrapper `json:"m"`
			}{},
			env: map[string]string{
				// it can only be the field X of the first element of the field Kids of the first element.
				"REC_M_K_O_KIDS_0_KIDS_0_X": "w",
			},
			result: &struct {
				M map[string]inlineWrapper `json:"m"`
			}{
				M: map[string]inlineWrapper{
					"k": {O: &inlineOuter{In: &inlineInner{Kids: []*inlineInner{{
						// the variable starts with the prefix of Up, so it is initialized.
						Up:   &inlineOuter{},
						Kids: []*inlineInner{{Up: &inlineOuter{X: "w"}}},
					}}}}},
				},
			},
		},
		{
			title: "map of a type with several fields of the same type",
			config: &struct {
				M map[string]segment `json:"m"`
			}{},
			env: map[string]string{
				"REC_M_K_TO_X": "3",
			},
			result: &struct {
				M map[string]segment `json:"m"`
			}{
				M: map[string]segment{"k": {To: point{X: 3}}},
			},
		},
		{
			title:  "map in a type pointing to itself with a key decoded twice",
			config: &mapNode{},
			env: map[string]string{
				"REC_M_K_VALUE": "v",
				// They can only be the field Z of the key "k", but nothing is read for a field of type interface{}.
				// So if the key "k" is decoded for each variable, it is decoded again after REC_M_K_VALUE was read,
				// whatever the order of the variables.
				"REC_M_K_Z_X": "1",
				"REC_M_K_Z_Y": "1",
			},
			result: &mapNode{M: map[string]mapNode{"k": {Value: "v", M: map[string]mapNode{}}}},
		},
		{
			title:  "map and field leading to the same prefix with a key decoded twice",
			config: &mapAndField{},
			env: map[string]string{
				"REC_M_K_VALUE": "v",
				// If the key "k" is decoded for each variable, it is decoded again after REC_M_K_VALUE was read,
				// without reading anything new.
				"REC_M_K_Z_X": "1",
				"REC_M_K_Z_Y": "1",
			},
			err: "the environment variables starting with REC_M_K can be read through several fields of lamenv.mapAndField: 'M' and 'MK'",
		},
		{
			title:  "field and slice leading to the same prefix",
			config: &fieldAndSlice{},
			env: map[string]string{
				// nothing is read for a field of type interface{}.
				"REC_L_0_Z_Q": "1",
			},
			// the prefix REC_L_0 is decoded through the field L_0. So, like a missing index, it ends the slice L.
			result: &fieldAndSlice{L0: &fieldAndSlice{}},
		},
		{
			title:  "pointer to itself",
			config: new(selfPointer),
			result: new(selfPointer),
		},
		{
			title: "map of a pointer to itself without any environment variable",
			config: &struct {
				M map[string]selfPointer `json:"m"`
			}{},
			result: &struct {
				M map[string]selfPointer `json:"m"`
			}{
				M: map[string]selfPointer{},
			},
		},
		{
			title: "map of a pointer to itself",
			config: &struct {
				M map[string]selfPointer `json:"m"`
			}{},
			env: map[string]string{
				// every pointer is followed, and the chain of a selfPointer comes back to itself without ending with a
				// value: the parser gives it no path, so no key is found.
				"REC_M_K": "1",
			},
			result: &struct {
				M map[string]selfPointer `json:"m"`
			}{
				M: map[string]selfPointer{},
			},
		},
		{
			title: "map of a slice of itself",
			config: &struct {
				M map[string]selfSlice `json:"m"`
			}{},
			env: map[string]string{
				// no variable can be decoded into a selfSlice, so no key is found.
				"REC_M_K_0": "1",
			},
			result: &struct {
				M map[string]selfSlice `json:"m"`
			}{
				M: map[string]selfSlice{},
			},
		},
		{
			title: "map of a slice of pointers to itself",
			config: &struct {
				M map[string]selfPointerSlice `json:"m"`
			}{},
			env: map[string]string{
				// no variable can be decoded into a selfPointerSlice, so no key is found.
				"REC_M_K_0": "1",
			},
			result: &struct {
				M map[string]selfPointerSlice `json:"m"`
			}{
				M: map[string]selfPointerSlice{},
			},
		},
		{
			title: "map of a slice of pointers to pointers to itself",
			config: &struct {
				M map[string]selfPointerPointerSlice `json:"m"`
			}{},
			env: map[string]string{
				// every pointer is followed, so a selfPointerPointerSlice contains itself:
				// no variable can be decoded into it, so no key is found.
				"REC_M_K_0": "1",
			},
			result: &struct {
				M map[string]selfPointerPointerSlice `json:"m"`
			}{
				M: map[string]selfPointerPointerSlice{},
			},
		},
		{
			title: "map of slices of a slice of itself",
			config: &struct {
				M map[string][]selfSlice `json:"m"`
			}{},
			env: map[string]string{
				// the elements of the slices contain themselves, so no key is found.
				"REC_M_K_0_0": "1",
			},
			result: &struct {
				M map[string][]selfSlice `json:"m"`
			}{
				M: map[string][]selfSlice{},
			},
		},
		{
			title: "map of types inlined into each other through several fields",
			config: &struct {
				M map[string]aliasRoot `json:"m"`
			}{},
			env: map[string]string{
				// the field Y of aliasLoop can be read through the fields L and O.B.L of aliasFork.
				"REC_M_K_Y": "1",
			},
			err: "too many possibilities available when choosing the key 'K'",
		},
	}
	for _, test := range testSuites {
		t.Run(test.title, func(t *testing.T) {
			for k, v := range test.env {
				t.Setenv(k, v)
			}
			// Before the fix, Unmarshal never returned, and the test binary failed with a stack overflow or a timeout.
			err := Unmarshal(test.config, []string{"REC"})
			if test.err != "" {
				// The error of a map can wrap the error expected, to tell the variable it's about.
				assert.ErrorContains(t, err, test.err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.result, test.config)
		})
	}
}

func TestUnmarshalRecursiveTypeAfterError(t *testing.T) {
	type concatNode struct {
		A  *concatNode `json:"a"`
		AA *concatNode `json:"a_a"`
		X  int         `json:"x"`
	}
	t.Setenv("ERR_A_A_X", "1")
	t.Setenv("REC_A_X", "2")
	l := New()
	require.EqualError(t, l.Unmarshal(&concatNode{}, []string{"ERR"}),
		"the environment variables starting with ERR_A_A can be read through several fields of lamenv.concatNode: 'A.A' and 'AA'")
	// the state of the decoding is restored after an error, so that the same Lamenv can decode the type again.
	c := &concatNode{}
	require.NoError(t, l.Unmarshal(c, []string{"REC"}))
	assert.Equal(t, &concatNode{A: &concatNode{X: 2}}, c)
}

// panickingText implements encoding.TextUnmarshaler, and panics when its text is "boom".
type panickingText struct {
	Value string
}

func (p *panickingText) UnmarshalText(text []byte) error {
	if string(text) == "boom" {
		panic("boom")
	}
	p.Value = string(text)
	return nil
}

type panickingList struct {
	Value panickingText  `json:"value"`
	Next  *panickingList `json:"next"`
}

func TestUnmarshalRecursiveTypeAfterPanic(t *testing.T) {
	t.Setenv("PNC_VALUE", "a")
	t.Setenv("PNC_NEXT_VALUE", "boom")
	t.Setenv("REC_VALUE", "a")
	t.Setenv("REC_NEXT_VALUE", "b")
	l := New()
	assert.PanicsWithValue(t, "boom", func() {
		_ = l.Unmarshal(&panickingList{}, []string{"PNC"})
	})
	// the state of the decoding is restored after a panic, so that the same Lamenv can decode the type again.
	list := &panickingList{}
	require.NoError(t, l.Unmarshal(list, []string{"REC"}))
	expected := &panickingList{
		Value: panickingText{Value: "a"},
		Next:  &panickingList{Value: panickingText{Value: "b"}},
	}
	assert.Equal(t, expected, list)
}

// referenceLamenv is the Lamenv that endpointRef and endpointText use, like a Lamenv kept in a package variable.
var referenceLamenv *Lamenv

// endpoint can fall back on another endpoint, decoded from the section its variable names:
// with REF_FALLBACK=BACKUP, BACKUP_URL is the URL of the fallback. Since the fields holding the other endpoint
// are not exported, the type isn't self-referencing for the decoder.
type endpoint struct {
	URL      string       `json:"url"`
	Fallback endpointRef  `json:"fallback"`
	Mirror   endpointText `json:"mirror"`
}

// endpointRef implements Unmarshaler by decoding the section its variable names with referenceLamenv.
type endpointRef struct {
	e *endpoint
}

func (r *endpointRef) UnmarshalEnv(parts []string) error {
	name, ok := os.LookupEnv(buildEnvVariable(parts))
	if !ok {
		return nil
	}
	r.e = &endpoint{}
	return referenceLamenv.Unmarshal(r.e, strings.Split(name, "_"))
}

// endpointText implements encoding.TextUnmarshaler by decoding the section its variable names with referenceLamenv.
type endpointText struct {
	e *endpoint
}

func (r *endpointText) UnmarshalText(text []byte) error {
	r.e = &endpoint{}
	return referenceLamenv.Unmarshal(r.e, strings.Split(string(text), "_"))
}

func TestUnmarshalTypeBeingDecodedFromAnUnmarshaler(t *testing.T) {
	// A call of Unmarshal made by an Unmarshaler, with the same Lamenv, decodes a new object,
	// even when the type of the object is being decoded by the call in progress.
	testSuites := []struct {
		title  string
		env    map[string]string
		result endpoint
	}{
		{
			title:  "with a prefix no longer than the one in progress, from UnmarshalEnv",
			env:    map[string]string{"REF_URL": "a", "REF_FALLBACK": "BACKUP", "BACKUP_URL": "b"},
			result: endpoint{URL: "a", Fallback: endpointRef{e: &endpoint{URL: "b"}}},
		},
		{
			title:  "with a prefix no longer than the one in progress, from UnmarshalText",
			env:    map[string]string{"REF_URL": "a", "REF_MIRROR": "BACKUP", "BACKUP_URL": "b"},
			result: endpoint{URL: "a", Mirror: endpointText{e: &endpoint{URL: "b"}}},
		},
		{
			title:  "the same section through two fields",
			env:    map[string]string{"REF_FALLBACK": "SHARED_DB", "REF_MIRROR": "SHARED_DB", "SHARED_DB_URL": "db"},
			result: endpoint{Fallback: endpointRef{e: &endpoint{URL: "db"}}, Mirror: endpointText{e: &endpoint{URL: "db"}}},
		},
	}
	for _, test := range testSuites {
		t.Run(test.title, func(t *testing.T) {
			for k, v := range test.env {
				t.Setenv(k, v)
			}
			referenceLamenv = New()
			var e endpoint
			if assert.NoError(t, referenceLamenv.Unmarshal(&e, []string{"REF"})) {
				assert.Equal(t, test.result, e)
			}
		})
	}
}

// sharedSection implements Unmarshaler by decoding the section NEST_SHARED with referenceLamenv, wherever it is.
type sharedSection struct {
	URL string
}

func (s *sharedSection) UnmarshalEnv(_ []string) error {
	var section struct {
		URL string `json:"url"`
	}
	err := referenceLamenv.Unmarshal(&section, []string{"NEST", "SHARED"})
	s.URL = section.URL
	return err
}

// ownSection implements Unmarshaler by decoding its own section with referenceLamenv.
type ownSection struct {
	URL string
}

func (s *ownSection) UnmarshalEnv(parts []string) error {
	var section struct {
		URL string `json:"url"`
	}
	err := referenceLamenv.Unmarshal(&section, parts)
	s.URL = section.URL
	return err
}

type sharingParentBase struct {
	Parent *sharingParent `json:"parent,omitempty"`
}

// sharingParent has two fields leading to the prefix of its parent, one of them through an inline field.
type sharingParent struct {
	Base   sharingParentBase `json:",inline"`
	Parent *sharingParent    `json:"parent,omitempty"`
	Name   string            `json:"name"`
	Shared sharedSection     `json:"shared"`
}

func TestUnmarshalRecursiveTypeWithVariablesReadByANestedCall(t *testing.T) {
	// The variables read by a call of Unmarshal made by an Unmarshaler with the same Lamenv
	// don't count as read through the field being decoded, like the variables an Unmarshaler reads with os.Getenv.
	// So they don't make the fields leading to the same prefix fail.
	type concatSection struct {
		A   *concatSection `json:"a"`
		AA  *concatSection `json:"a_a"`
		Own ownSection     `json:"own"`
	}
	t.Run("a section shared by every value", func(t *testing.T) {
		// NEST_PARENT_NAEM starts with the prefix of the fields Base.Parent and Parent, but no field reads it.
		t.Setenv("NEST_PARENT_NAEM", "x")
		t.Setenv("NEST_SHARED_URL", "u")
		referenceLamenv = New()
		p := &sharingParent{}
		if assert.NoError(t, referenceLamenv.Unmarshal(p, []string{"NEST"})) {
			assert.Equal(t, &sharingParent{
				Base:   sharingParentBase{Parent: &sharingParent{Shared: sharedSection{URL: "u"}}},
				Shared: sharedSection{URL: "u"},
			}, p)
		}
	})
	t.Run("the section of the value", func(t *testing.T) {
		// NEST_A_A_OWN_URL is read through the field A.A, so the field AA isn't decoded.
		t.Setenv("NEST_A_A_OWN_URL", "u")
		referenceLamenv = New()
		c := &concatSection{}
		if assert.NoError(t, referenceLamenv.Unmarshal(c, []string{"NEST"})) {
			assert.Equal(t, &concatSection{A: &concatSection{A: &concatSection{Own: ownSection{URL: "u"}}}}, c)
		}
	})
}

func TestUnmarshal(t *testing.T) {
	testSuites := []struct {
		title  string
		parts  []string
		config any
		env    map[string]string
		result any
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
				Any     *any                      `json:"any,omitempty"`
				Proxy   *proxyWithUndecodedInline `json:"proxy,omitempty"`
			}{},
			// decode reads nothing into these kinds, so the pointers are left nil.
			env: map[string]string{
				"PREFIX_MATCH_UINTPTR": "1",
				"PREFIX_MATCH_COMPLEX": "1",
				"PREFIX_MATCH_ANY":     "1",
				"PREFIX_MATCH_PROXY":   "1",
			},
			result: &struct {
				Uintptr *uintptr                  `json:"uintptr,omitempty"`
				Complex *complex128               `json:"complex,omitempty"`
				Any     *any                      `json:"any,omitempty"`
				Proxy   *proxyWithUndecodedInline `json:"proxy,omitempty"`
			}{},
		},
		{
			title: "omitempty reads a pointer to a pointer",
			parts: []string{"PREFIX_MATCH"},
			config: &struct {
				Pointer **int `json:"pointer,omitempty"`
			}{},
			// decode follows every pointer, so the pointer to a pointer reads its variable, like the int it ends with.
			env: map[string]string{
				"PREFIX_MATCH_POINTER": "1",
			},
			result: &struct {
				Pointer **int `json:"pointer,omitempty"`
			}{
				Pointer: new(new(1)),
			},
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
				t.Setenv(k, v)
			}
			err := Unmarshal(test.config, test.parts)
			require.NoError(t, err)
			assert.Equal(t, test.result, test.config)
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
		config any
		env    map[string]string
		result any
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
			require.NoError(t, err)
			assert.Equal(t, test.result, test.config)
		})
	}
}

func TestMarshal(t *testing.T) {
	testSuite := []struct {
		title  string
		conf   any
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
				"D":     "1",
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
				"D":     "1",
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
				"MAP2_SUPER_FUN": "1",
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
			// t.Setenv restores each variable when the subtest ends; os.Unsetenv makes it absent until Marshal writes it.
			for k := range test.result {
				t.Setenv(k, "")
				require.NoError(t, os.Unsetenv(k))
			}
			for _, e := range test.resultNotExist {
				t.Setenv(e, "")
				require.NoError(t, os.Unsetenv(e))
			}
			err := Marshal(test.conf, test.parts)
			require.NoError(t, err)
			for k, v := range test.result {
				assert.Equal(t, v, os.Getenv(k))
			}
			for _, e := range test.resultNotExist {
				_, ok := os.LookupEnv(e)
				assert.False(t, ok, "variable %s exists and it shouldn't", e)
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
		I any   `json:"i"`
		B iOnly `json:"b"`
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
	// Every pointer is followed, so the parser models the field F as a leaf, like the int it ends with:
	// DET_A_N_F can be the field F of the key "a_n", or N.F of the key "a".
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
		config func() any
		env    map[string]string
		result any
		err    string
	}{
		{
			title:  "resolved by a variable of a parent field",
			config: func() any { return &map[string]value{} },
			env: map[string]string{
				"DET_A_X":   "1",
				"DET_A_B_X": "2",
			},
			result: &map[string]value{"a": {X: 1, B: inner{X: 2}}},
		},
		{
			title:  "resolved by a variable of a sibling field",
			config: func() any { return &map[string]value{} },
			env: map[string]string{
				"DET_A_B_X": "1",
				"DET_A_B_Y": "2",
			},
			result: &map[string]value{"a": {B: inner{X: 1, Y: 2}}},
		},
		{
			title:  "not resolved",
			config: func() any { return &map[string]value{} },
			env: map[string]string{
				"DET_A_B_X": "1",
				"DET_C_B_X": "2",
			},
			err: "unable to choose the map key of the variable DET_A_B_X: too many possibilities available when choosing the key 'A'",
		},
		{
			title:  "read by several keys",
			config: func() any { return &map[string]value{} },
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
			config: func() any { return &map[string]value{} },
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
			config: func() any { return &map[string][]element{} },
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
			config: func() any { return &map[string]withMapBC{} },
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
			config: func() any { return &map[string]withNestedMap{} },
			env: map[string]string{
				// it can be the field B.M.K of the key "a", or the key "k" of the field M of the key "a_b".
				// The key "a" is decoded first and reads it. The map M of the key "a_b" only looks at the variables
				// not read yet, so it doesn't read it.
				"DET_A_B_M_K": "1",
				"DET_A_B_Z":   "2",
				"DET_A_M_X":   "3",
			},
			result: func() any {
				a := withNestedMap{M: map[string]int{"x": 3}}
				a.B.M.K = 1
				return &map[string]withNestedMap{"a": a, "a_b": {M: map[string]int{}, Z: 2}}
			}(),
		},
		{
			title:  "read by several keys of a map in the value",
			config: func() any { return &map[string]withMap{} },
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
			config: func() any { return &map[string]withAddresses{} },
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
			config: func() any { return &map[string]withSecret{} },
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
			config: func() any { return &map[string]withInlined{} },
			env: map[string]string{
				// it is read by the field X of the inlined struct, and by the field X.
				"DET_K_X": "1",
				"DET_K_Y": "2",
			},
			result: &map[string]withInlined{"k": {S: xOnly{X: 1}, X: 1, Y: 2}},
		},
		{
			title:  "not read by every key it can belong to",
			config: func() any { return &map[string]server{} },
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
			config: func() any { return &map[string]withAddress{} },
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
			config: func() any { return &map[string]withSlice{} },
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
			config: func() any { return &map[string]withSliceAndField{} },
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
			config: func() any { return &map[string]withInterface{} },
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
			config: func() any { return &map[string]withArray{} },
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
			title:  "read by several keys through a pointer to a pointer",
			config: func() any { return &map[string]withPtrPtr{} },
			env:    leafEnv,
			// decode follows every pointer of F, like for an int: the key "a" reads DET_A_N_F as N.F,
			// and the key "a_n" reads it as F.
			err: "the variable DET_A_N_F is read by several keys: 'a', 'a_n'",
		},
		{
			title:  "not read by a func",
			config: func() any { return &map[string]withFunc{} },
			env:    leafEnv,
			result: &map[string]withFunc{"a": {N: fOnly{F: 3}, X: 2}, "a_n": {X: 1}},
		},
		{
			title:  "not read by a chan",
			config: func() any { return &map[string]withChan{} },
			env:    leafEnv,
			result: &map[string]withChan{"a": {N: fOnly{F: 3}, X: 2}, "a_n": {X: 1}},
		},
		{
			title:  "not read by a complex64",
			config: func() any { return &map[string]withComplex64{} },
			env:    leafEnv,
			result: &map[string]withComplex64{"a": {N: fOnly{F: 3}, X: 2}, "a_n": {X: 1}},
		},
		{
			title:  "not read by a complex128",
			config: func() any { return &map[string]withComplex128{} },
			env:    leafEnv,
			result: &map[string]withComplex128{"a": {N: fOnly{F: 3}, X: 2}, "a_n": {X: 1}},
		},
		{
			title:  "not read by a uintptr",
			config: func() any { return &map[string]withUintptr{} },
			env:    leafEnv,
			result: &map[string]withUintptr{"a": {N: fOnly{F: 3}, X: 2}, "a_n": {X: 1}},
		},
		{
			title:  "finding a key only through a variable another key reads",
			config: func() any { return &map[string]withTaggedAddressA{} },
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
			config: func() any { return &map[string]withTaggedAddressZ{} },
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
			config: func() any { return &map[string]withTaggedAddressZ{} },
			env: map[string]string{
				// It sorts before DET_K_Z, but the key "k" is still decoded first.
				"DET_K_B_X": "h:1",
				"DET_K_Z":   "1",
			},
			result: &map[string]withTaggedAddressZ{"k": {B: address{Host: "h", Port: "1"}, Z: 1}},
		},
		{
			title:  "read by several keys when one is an Unmarshaler",
			config: func() any { return &map[string]withSecretAndField{} },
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
			config: func() any { return &map[string]withSecretAndField{} },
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
			for range 50 {
				config := test.config()
				err := Unmarshal(config, []string{"DET"})
				if test.err != "" {
					require.EqualError(t, err, test.err)
					continue
				}
				require.NoError(t, err)
				require.Equal(t, test.result, config)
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
		config func() any
		env    map[string]string
		result any
		err    string
	}{
		{
			title:  "read by several keys",
			config: func() any { return &map[string]value{} },
			env: map[string]string{
				"SAME_A_X":   "1",
				"SAME_A_B_X": "2",
				"SAME_A_B_S": "7",
			},
			err: "the variable SAME_A_B_S is read by several keys: 'a', 'a_b'",
		},
		{
			title:  "read by an Unmarshaler only",
			config: func() any { return &map[string]value{} },
			env: map[string]string{
				"SAME_A_B_X": "2",
				"SAME_A_B_S": "7",
			},
			result: &map[string]value{"a_b": {S: "7", X: 2}},
		},
		{
			title:  "read by several keys, as the variable named after one of them",
			config: func() any { return &map[string]passwordOrFile{} },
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
			for range 50 {
				unmarshalerLamenv = New()
				config := test.config()
				err := unmarshalerLamenv.Unmarshal(config, []string{"SAME"})
				if test.err != "" {
					require.EqualError(t, err, test.err)
					continue
				}
				require.NoError(t, err)
				require.Equal(t, test.result, config)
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
			for range 50 {
				unmarshalerLamenv = New()
				c := map[string]database{}
				require.NoError(t, unmarshalerLamenv.Unmarshal(&c, test.prefix))
				require.Equal(t, test.result, c)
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
	require.NoError(t, l.Unmarshal(&c, []string{"DROP"}))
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
		config any
		env    map[string]string
		result any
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

func TestUnmarshalKeepsTheArrayOfTheCallerParts(t *testing.T) {
	t.Setenv("KCPU_A", "1")
	t.Setenv("KCPU_B", "2")
	parts := make([]string, 1, 4)
	parts[0] = "KCPU"
	var v struct{ A, B int }
	require.NoError(t, Unmarshal(&v, parts))
	assert.Equal(t, 1, v.A)
	assert.Equal(t, 2, v.B)
	assert.Equal(t, []string{"KCPU", "", "", ""}, parts[:cap(parts)])
}

func TestMarshalKeepsTheArrayOfTheCallerParts(t *testing.T) {
	t.Setenv("KCPM_A", "")
	t.Setenv("KCPM_B", "")
	parts := make([]string, 1, 4)
	parts[0] = "KCPM"
	require.NoError(t, Marshal(&struct{ A, B int }{A: 1, B: 2}, parts))
	assert.Equal(t, "1", os.Getenv("KCPM_A"))
	assert.Equal(t, "2", os.Getenv("KCPM_B"))
	assert.Equal(t, []string{"KCPM", "", "", ""}, parts[:cap(parts)])
}

func TestCopyOfLamenvKeepsItsTags(t *testing.T) {
	t.Setenv("CLT_OTHER", "1")
	l := New().AddTagSupport("a")
	c := *l
	c.AddTagSupport("b")
	l.AddTagSupport("x")
	var v struct {
		F int `b:"other"`
	}
	require.NoError(t, c.Unmarshal(&v, []string{"CLT"}))
	assert.Equal(t, 1, v.F)
}

func TestOverrideTagSupportKeepsTheCallerSlice(t *testing.T) {
	tags := make([]string, 1, 4)
	tags[0] = "a"
	New().OverrideTagSupport(tags...).AddTagSupport("b")
	assert.Equal(t, []string{"a", "", "", ""}, tags[:cap(tags)])
}

func TestLamenv_UnmarshalSeveralTimes(t *testing.T) {
	type value struct {
		X int `json:"x"`
	}
	t.Setenv("TWICE_K_X", "1")
	l := New()
	for i := 1; i <= 2; i++ {
		c := map[string]value{}
		require.NoError(t, l.Unmarshal(&c, []string{"TWICE"}))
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
	require.NoError(t, l.Unmarshal(&c, []string{"LATE"}))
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
	require.NoError(t, reentrantLamenv.Unmarshal(&v, []string{"REENTRANT"}))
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
	require.NoError(t, reentrantLamenv.Unmarshal(&v, []string{"REENTRANT"}))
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
	require.NoError(t, reentrantLamenv.Unmarshal(&v, []string{"REENTRANT"}))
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
	require.NoError(t, reentrantLamenv.Unmarshal(&v, []string{"REENTRANT"}))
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
	require.NoError(t, reentrantLamenv.Unmarshal(&v, []string{"COPY"}))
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
	require.NoError(t, reentrantLamenv.Unmarshal(&v, []string{"COPY"}))
	assert.Equal(t, map[string]int{"a": 1}, v.C.M)
	// Like a new Lamenv, the copy made during the call starts its next call with every variable set:
	// COPY_M_A, read during the call, and COPY_M_B, set after it.
	t.Setenv("COPY_M_B", "2")
	m := map[string]int{}
	require.NoError(t, copiedLamenv.Unmarshal(&m, []string{"COPY", "M"}))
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
	require.NoError(t, reentrantLamenv.Unmarshal(&v, []string{"RESTORE"}))
	assert.Equal(t, map[string]int{"a": 1}, v.M)
	// A copy made during a call, put back into the Lamenv once the call has ended, doesn't bring the call back:
	// the next call starts with every variable set, RESTORE_M_A, read during the call, and RESTORE_M_B, set after it.
	*reentrantLamenv = savedLamenv
	t.Setenv("RESTORE_M_B", "2")
	m := map[string]int{}
	require.NoError(t, reentrantLamenv.Unmarshal(&m, []string{"RESTORE", "M"}))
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
	require.NoError(t, l.Unmarshal(&m, []string{"PANIC", "M"}))
	assert.Equal(t, map[string]int{"k": 1}, m)
}

func TestUnmarshalInvalidObject(t *testing.T) {
	t.Setenv("INVALID_A", "x")
	testSuite := []struct {
		name   string
		object any
		want   string
	}{
		{name: "nil", object: nil, want: "lamenv: Unmarshal(nil)"},
		{name: "nil pointer", object: (*struct{ A string })(nil), want: "lamenv: Unmarshal(nil *struct { A string })"},
		{name: "struct by value", object: struct{ A string }{}, want: "lamenv: Unmarshal(non-pointer struct { A string })"},
		{name: "nil map", object: map[string]string(nil), want: "lamenv: Unmarshal(nil map[string]string)"},
		{name: "string", object: "x", want: "lamenv: Unmarshal(non-pointer string)"},
	}
	for _, test := range testSuite {
		t.Run(test.name, func(t *testing.T) {
			var err error
			require.NotPanics(t, func() { err = Unmarshal(test.object, []string{"INVALID"}) })
			var invalid *InvalidUnmarshalError
			require.ErrorAs(t, err, &invalid)
			assert.EqualError(t, err, test.want)
		})
	}
}

// mapWithUnmarshalEnv is a map whose method UnmarshalEnv, with a value receiver, fills it.
type mapWithUnmarshalEnv map[string]string

func (m mapWithUnmarshalEnv) UnmarshalEnv(parts []string) error {
	m["parts"] = strings.Join(parts, "_")
	return nil
}

// mapWithPointerUnmarshalEnv is a map whose method UnmarshalEnv, with a pointer receiver, fills it.
type mapWithPointerUnmarshalEnv map[string]string

func (m *mapWithPointerUnmarshalEnv) UnmarshalEnv(parts []string) error {
	(*m)["parts"] = strings.Join(parts, "_")
	return nil
}

// mapWithUnmarshalText is a map whose method UnmarshalText, with a value receiver, fills it.
type mapWithUnmarshalText map[string]string

func (m mapWithUnmarshalText) UnmarshalText(text []byte) error {
	m["text"] = string(text)
	return nil
}

// mapWithPointerUnmarshalText is a map whose method UnmarshalText, with a pointer receiver, fills it.
type mapWithPointerUnmarshalText map[string]string

func (m *mapWithPointerUnmarshalText) UnmarshalText(text []byte) error {
	(*m)["text"] = string(text)
	return nil
}

// mapReplacedByUnmarshalEnv is a map whose method UnmarshalEnv, with a pointer receiver, puts a new map in its place.
type mapReplacedByUnmarshalEnv map[string]string

func (m *mapReplacedByUnmarshalEnv) UnmarshalEnv(parts []string) error {
	*m = mapReplacedByUnmarshalEnv{"parts": strings.Join(parts, "_")}
	return nil
}

// mapReplacedByUnmarshalText is a map whose method UnmarshalText, with a pointer receiver, puts a new map in its place.
type mapReplacedByUnmarshalText map[string]string

func (m *mapReplacedByUnmarshalText) UnmarshalText(text []byte) error {
	*m = mapReplacedByUnmarshalText{"text": string(text)}
	return nil
}

// mapReplacedByFailingUnmarshalEnv is a map whose method UnmarshalEnv, with a pointer receiver, puts a new map in its
// place, then returns an error.
type mapReplacedByFailingUnmarshalEnv map[string]string

func (m *mapReplacedByFailingUnmarshalEnv) UnmarshalEnv(parts []string) error {
	*m = mapReplacedByFailingUnmarshalEnv{"parts": strings.Join(parts, "_")}
	return errors.New("replaced, then failed")
}

// mapReplacedByNil is a map whose method UnmarshalEnv, with a pointer receiver, puts a nil map in its place.
type mapReplacedByNil map[string]string

func (m *mapReplacedByNil) UnmarshalEnv([]string) error {
	*m = nil
	return nil
}

func TestUnmarshalMapByValue(t *testing.T) {
	t.Setenv("BYVALUE", "e")
	t.Setenv("BYVALUE_C", "d")
	testSuite := []struct {
		name   string
		object any
		want   any
		// err is the error returned, none when it's empty.
		err string
	}{
		{name: "map", object: map[string]string{"a": "b"}, want: map[string]string{"a": "b", "c": "d"}},
		{name: "UnmarshalEnv", object: mapWithUnmarshalEnv{"a": "b"}, want: mapWithUnmarshalEnv{"a": "b", "parts": "BYVALUE"}},
		{name: "UnmarshalEnv with a pointer receiver", object: mapWithPointerUnmarshalEnv{"a": "b"}, want: mapWithPointerUnmarshalEnv{"a": "b", "parts": "BYVALUE"}},
		{name: "UnmarshalText", object: mapWithUnmarshalText{"a": "b"}, want: mapWithUnmarshalText{"a": "b", "text": "e"}},
		{name: "UnmarshalText with a pointer receiver", object: mapWithPointerUnmarshalText{"a": "b"}, want: mapWithPointerUnmarshalText{"a": "b", "text": "e"}},
		{name: "UnmarshalEnv replacing the map", object: mapReplacedByUnmarshalEnv{"stale": "x"}, want: mapReplacedByUnmarshalEnv{"parts": "BYVALUE"}},
		{name: "UnmarshalText replacing the map", object: mapReplacedByUnmarshalText{"stale": "x"}, want: mapReplacedByUnmarshalText{"text": "e"}},
		{name: "UnmarshalEnv replacing the map, then failing", object: mapReplacedByFailingUnmarshalEnv{"stale": "x"}, want: mapReplacedByFailingUnmarshalEnv{"parts": "BYVALUE"}, err: "replaced, then failed"},
		{name: "UnmarshalEnv replacing the map with nil", object: mapReplacedByNil{"stale": "x"}, want: mapReplacedByNil{}},
	}
	for _, test := range testSuite {
		t.Run(test.name, func(t *testing.T) {
			err := Unmarshal(test.object, []string{"BYVALUE"})
			if test.err == "" {
				require.NoError(t, err)
			} else {
				require.EqualError(t, err, test.err)
			}
			assert.Equal(t, test.want, test.object)
		})
	}
}

// floatMapReplacedByUnmarshalEnv is a map with float keys whose method UnmarshalEnv, with a pointer receiver, puts a new
// map in its place.
type floatMapReplacedByUnmarshalEnv map[float64]string

func (m *floatMapReplacedByUnmarshalEnv) UnmarshalEnv([]string) error {
	*m = floatMapReplacedByUnmarshalEnv{1: "new"}
	return nil
}

// floatMapFilledByUnmarshalEnv is a map with float keys whose method UnmarshalEnv, with a value receiver, fills the map
// in place. The decoding can't fill a map with float keys by itself: it only decodes a map with string keys.
type floatMapFilledByUnmarshalEnv map[float64]string

func (m floatMapFilledByUnmarshalEnv) UnmarshalEnv([]string) error {
	m[1] = "a"
	m[2] = "b"
	return nil
}

func TestUnmarshalMapByValueWithNaNKey(t *testing.T) {
	t.Run("replaced", func(t *testing.T) {
		m := floatMapReplacedByUnmarshalEnv{math.NaN(): "stale"}
		require.NoError(t, Unmarshal(m, []string{"NANREPLACED"}))
		assert.Len(t, m, 1)
		assert.Equal(t, "new", m[1])
	})
	t.Run("filled in place", func(t *testing.T) {
		m := floatMapFilledByUnmarshalEnv{math.NaN(): "kept"}
		require.NoError(t, Unmarshal(m, []string{"NANINPLACE"}))
		assert.Len(t, m, 3)
		assert.Equal(t, "a", m[1])
		assert.Equal(t, "b", m[2])
	})
}

func TestMarshalNil(t *testing.T) {
	// NIL is unset during the test, and set back as it was after it.
	t.Setenv("NIL", "")
	require.NoError(t, os.Unsetenv("NIL"))
	assert.NotPanics(t, func() { assert.NoError(t, Marshal(nil, []string{"NIL"})) })
	_, ok := os.LookupEnv("NIL")
	assert.False(t, ok, "variable NIL exists and it shouldn't")
}

// invalidObjectField implements Unmarshaler by calling the method Unmarshal of the Lamenv decoding it with nil.
// It keeps the error of that call instead of returning it, so the call decoding it goes on.
type invalidObjectField struct {
	err error
}

func (f *invalidObjectField) UnmarshalEnv(parts []string) error {
	f.err = reentrantLamenv.Unmarshal(nil, parts)
	return nil
}

func TestLamenv_UnmarshalInvalidObjectFromUnmarshaler(t *testing.T) {
	t.Setenv("INVALID_A", "x")
	t.Setenv("INVALID_M_K", "v")
	reentrantLamenv = New()
	var s struct {
		Nested invalidObjectField
		M      map[string]string
		A      string
	}
	require.NoError(t, reentrantLamenv.Unmarshal(&s, []string{"INVALID"}))
	var invalid *InvalidUnmarshalError
	require.ErrorAs(t, s.Nested.err, &invalid)
	require.EqualError(t, s.Nested.err, "lamenv: Unmarshal(nil)")
	// The failed nested call leaves the state of the call in progress alone: the fields decoded after it read their
	// variables, also the map, which only looks at the variables not read yet.
	assert.Equal(t, map[string]string{"k": "v"}, s.M)
	assert.Equal(t, "x", s.A)
}

func TestMarshalFloat(t *testing.T) {
	type f64 = struct {
		F float64 `json:"f"`
	}
	type f32 = struct {
		F float32 `json:"f"`
	}
	testSuite := []struct {
		name string
		// object is what is written, and empty is a new value of the same type to read it back into.
		object any
		empty  any
		want   string
	}{
		{name: "decimals", object: &f64{F: 1.23456789}, empty: &f64{}, want: "1.23456789"},
		{name: "small", object: &f64{F: 1.23456789e-7}, empty: &f64{}, want: "1.23456789e-07"},
		{name: "integer", object: &f64{F: 1e6}, empty: &f64{}, want: "1000000"},
		{name: "large", object: &f64{F: 1e21}, empty: &f64{}, want: "1e+21"},
		{name: "one", object: &f64{F: 1}, empty: &f64{}, want: "1"},
		{name: "zero", object: &f64{F: 0}, empty: &f64{}, want: "0"},
		{name: "negative", object: &f64{F: -2.5}, empty: &f64{}, want: "-2.5"},
		{name: "float32", object: &f32{F: 0.1}, empty: &f32{}, want: "0.1"},
		{name: "float32 small", object: &f32{F: 1e-7}, empty: &f32{}, want: "1e-07"},
		{name: "smallest decimal", object: &f64{F: 1e-6}, empty: &f64{}, want: "0.000001"},
		{name: "float32 smallest decimal", object: &f32{F: 1e-6}, empty: &f32{}, want: "0.000001"},
		{name: "largest decimal", object: &f64{F: math.Nextafter(1e21, 0)}, empty: &f64{}, want: "999999999999999900000"},
		{name: "float32 large", object: &f32{F: 1e21}, empty: &f32{}, want: "1e+21"},
		{name: "infinity", object: &f64{F: math.Inf(1)}, empty: &f64{}, want: "+Inf"},
		{name: "nan", object: &f64{F: math.NaN()}, empty: &f64{}, want: "NaN"},
	}
	for _, test := range testSuite {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("FLOAT_F", "")
			require.NoError(t, Marshal(test.object, []string{"FLOAT"}))
			assert.Equal(t, test.want, os.Getenv("FLOAT_F"))
			require.NoError(t, Unmarshal(test.empty, []string{"FLOAT"}))
			// assert.Equal would treat NaN as different from itself, but fmt prints it as NaN.
			assert.Equal(t, fmt.Sprint(test.object), fmt.Sprint(test.empty))
		})
	}
}

// sparePrefix returns the parts {first} in a slice with room left. Every append of the library to it would share
// the array of the caller, whatever the growth strategy of append is.
func sparePrefix(first string) []string {
	parts := make([]string, 1, 32)
	parts[0] = first
	return parts
}

// keepingUnmarshaler is an Unmarshaler that keeps the parts it gets.
type keepingUnmarshaler struct {
	X     string `json:"x"`
	parts []string
}

func (k *keepingUnmarshaler) UnmarshalEnv(parts []string) error {
	k.parts = parts
	return nil
}

// changingUnmarshaler is an Unmarshaler that changes the parts it gets.
type changingUnmarshaler struct{}

func (changingUnmarshaler) UnmarshalEnv(parts []string) error {
	parts[2] = "z"
	return nil
}

// keepingMarshaler is a Marshaler that appends the parts it gets to the list it points to.
type keepingMarshaler struct {
	into *[][]string
}

func (k keepingMarshaler) MarshalEnv(parts []string) error {
	*k.into = append(*k.into, parts)
	return nil
}

// changingMarshaler is a Marshaler that changes the parts it gets.
type changingMarshaler struct{}

func (changingMarshaler) MarshalEnv(parts []string) error {
	parts[2] = "z"
	return nil
}

func TestUnmarshalerKeepsItsParts(t *testing.T) {
	t.Run("struct field", func(t *testing.T) {
		var object struct {
			A struct {
				B struct {
					K   keepingUnmarshaler `json:"k"`
					Two string             `json:"two"`
				} `json:"b"`
			} `json:"a"`
		}
		require.NoError(t, Unmarshal(&object, sparePrefix("KEEP")))
		assert.Equal(t, []string{"KEEP", "a", "b", "k"}, object.A.B.K.parts)
	})
	t.Run("slice element", func(t *testing.T) {
		t.Setenv("KEEPS_S_0_X", "a")
		t.Setenv("KEEPS_S_1_X", "b")
		t.Setenv("KEEPS_S_2_X", "c")
		var object struct {
			S []keepingUnmarshaler `json:"s"`
		}
		require.NoError(t, Unmarshal(&object, sparePrefix("KEEPS")))
		require.Len(t, object.S, 3)
		for i, element := range object.S {
			assert.Equal(t, []string{"KEEPS", "s", strconv.Itoa(i)}, element.parts)
		}
	})
	t.Run("map key", func(t *testing.T) {
		t.Setenv("KEEPM_M_ALPHA_X", "1")
		t.Setenv("KEEPM_M_BETA_X", "2")
		var object struct {
			M map[string]keepingUnmarshaler `json:"m"`
		}
		require.NoError(t, Unmarshal(&object, sparePrefix("KEEPM")))
		require.Len(t, object.M, 2)
		for key, element := range object.M {
			assert.Equal(t, []string{"KEEPM", "m", key}, element.parts)
		}
	})
	t.Run("object of the call", func(t *testing.T) {
		parts := sparePrefix("KEEPT")
		var object keepingUnmarshaler
		require.NoError(t, Unmarshal(&object, parts))
		assert.Equal(t, []string{"KEEPT"}, object.parts)
		// the method got a copy, not the caller's slice
		assert.NotSame(t, &parts[0], &object.parts[0])
	})
}

func TestUnmarshalerChangingItsPartsKeepsTheNextFields(t *testing.T) {
	t.Setenv("CHGU_A_B_TWO", "right")
	t.Setenv("CHGU_A_Z_TWO", "wrong")
	var object struct {
		A struct {
			B struct {
				K   changingUnmarshaler `json:"k"`
				Two string              `json:"two"`
			} `json:"b"`
		} `json:"a"`
	}
	require.NoError(t, Unmarshal(&object, sparePrefix("CHGU")))
	assert.Equal(t, "right", object.A.B.Two)
}

func TestUnmarshalerChangingItsPartsKeepsTheCallerParts(t *testing.T) {
	parts := sparePrefix("TOP")
	parts = append(parts, "x", "y")
	require.NoError(t, Unmarshal(&changingUnmarshaler{}, parts))
	assert.Equal(t, []string{"TOP", "x", "y"}, parts)
}

func TestMarshalerKeepsItsParts(t *testing.T) {
	t.Run("struct field", func(t *testing.T) {
		t.Setenv("KEEP_A_B_TWO", "")
		var got [][]string
		var object struct {
			A struct {
				B struct {
					K   keepingMarshaler `json:"k"`
					Two string           `json:"two"`
				} `json:"b"`
			} `json:"a"`
		}
		object.A.B.K.into = &got
		require.NoError(t, Marshal(&object, sparePrefix("KEEP")))
		assert.Equal(t, [][]string{{"KEEP", "a", "b", "k"}}, got)
	})
	t.Run("slice element and map key", func(t *testing.T) {
		var got [][]string
		object := struct {
			S []keepingMarshaler          `json:"s"`
			M map[string]keepingMarshaler `json:"m"`
		}{
			S: []keepingMarshaler{{into: &got}, {into: &got}},
			M: map[string]keepingMarshaler{"alpha": {into: &got}, "beta": {into: &got}},
		}
		require.NoError(t, Marshal(&object, sparePrefix("KEEPSM")))
		assert.ElementsMatch(t, [][]string{
			{"KEEPSM", "s", "0"},
			{"KEEPSM", "s", "1"},
			{"KEEPSM", "m", "alpha"},
			{"KEEPSM", "m", "beta"},
		}, got)
	})
}

func TestMarshalerChangingItsPartsKeepsTheNextFields(t *testing.T) {
	t.Setenv("CHGM_A_B_TWO", "")
	t.Setenv("CHGM_A_Z_TWO", "")
	var object struct {
		A struct {
			B struct {
				K   changingMarshaler `json:"k"`
				Two string            `json:"two"`
			} `json:"b"`
		} `json:"a"`
	}
	object.A.B.Two = "v"
	require.NoError(t, Marshal(&object, sparePrefix("CHGM")))
	assert.Equal(t, "v", os.Getenv("CHGM_A_B_TWO"))
	assert.Empty(t, os.Getenv("CHGM_A_Z_TWO"))
}

func TestMarshalerChangingItsPartsKeepsTheCallerParts(t *testing.T) {
	parts := sparePrefix("TOP")
	parts = append(parts, "x", "y")
	require.NoError(t, Marshal(changingMarshaler{}, parts))
	assert.Equal(t, []string{"TOP", "x", "y"}, parts)
}

// A nil slice of parts stays nil and an empty one stays empty, as in the call to the method.
func TestMethodsGetNilOrEmptyParts(t *testing.T) {
	for name, parts := range map[string][]string{"nil": nil, "empty": {}} {
		t.Run(name, func(t *testing.T) {
			var unmarshaled keepingUnmarshaler
			require.NoError(t, Unmarshal(&unmarshaled, parts))
			var marshaled [][]string
			require.NoError(t, Marshal(keepingMarshaler{into: &marshaled}, parts))
			require.Len(t, marshaled, 1)
			if parts == nil {
				assert.Nil(t, unmarshaled.parts)
				assert.Nil(t, marshaled[0])
			} else {
				assert.NotNil(t, unmarshaled.parts)
				assert.Empty(t, unmarshaled.parts)
				assert.NotNil(t, marshaled[0])
				assert.Empty(t, marshaled[0])
			}
		})
	}
}

func TestFieldTagIgnored(t *testing.T) {
	t.Run("unmarshal", func(t *testing.T) {
		t.Setenv("IGN_SECRET", "from-env")
		t.Setenv("IGN_NAME", "web")
		object := struct {
			Name   string
			Secret string `json:"-"`
		}{Secret: "kept"}
		require.NoError(t, Unmarshal(&object, []string{"IGN"}))
		assert.Equal(t, "web", object.Name)
		assert.Equal(t, "kept", object.Secret)
	})
	t.Run("marshal", func(t *testing.T) {
		require.NoError(t, os.Unsetenv("IGM_SECRET"))
		t.Setenv("IGM_NAME", "")
		object := &struct {
			Name     string
			Password string `json:"-"`
			Secret   string `yaml:"-,omitempty"`
		}{Name: "web", Password: "s3cret", Secret: "s3cret"}
		require.NoError(t, Marshal(object, []string{"IGM"}))
		assert.Equal(t, "web", os.Getenv("IGM_NAME"))
		for _, name := range []string{"IGM_PASSWORD", "IGM_SECRET"} {
			_, ok := os.LookupEnv(name)
			assert.False(t, ok, name)
		}
	})
}

func TestFieldTagWithoutNameRoundTrip(t *testing.T) {
	type service struct {
		Port  int      `json:",omitempty"`
		Hosts []string `yaml:","`
	}
	type config struct {
		Services map[string]service `json:"services"`
	}
	t.Setenv("ROUND_SERVICES_WEB_PORT", "")
	t.Setenv("ROUND_SERVICES_WEB_HOSTS_0", "")
	t.Setenv("ROUND_SERVICES_WEB_HOSTS_1", "")
	t.Setenv("ROUND_SERVICES_DB_PORT", "")
	t.Setenv("ROUND_SERVICES_DB_HOSTS_0", "")
	t.Setenv("ROUND_SERVICES_DB_HOSTS_1", "")
	require.NoError(t, os.Unsetenv("ROUND_SERVICES_DB_HOSTS_1"))
	expected := config{Services: map[string]service{
		"web": {Port: 80, Hosts: []string{"a", "b"}},
		"db":  {Port: 5432, Hosts: []string{"c"}},
	}}
	require.NoError(t, Marshal(&expected, []string{"ROUND"}))
	assert.Equal(t, "80", os.Getenv("ROUND_SERVICES_WEB_PORT"))
	var actual config
	require.NoError(t, Unmarshal(&actual, []string{"ROUND"}))
	assert.Equal(t, expected, actual)
}

func TestUnmarshalStructFieldTagWithoutName(t *testing.T) {
	t.Setenv("TAGSTRUCT_PORT_A", "8")
	type inner struct {
		A int `json:"a"`
	}
	var object struct {
		Port inner `json:",omitempty"`
	}
	require.NoError(t, Unmarshal(&object, []string{"TAGSTRUCT"}))
	assert.Equal(t, inner{A: 8}, object.Port)
}

func TestLamenv_TagSupportOrder(t *testing.T) {
	type object struct {
		F string `json:"from_json" env:"from_env"`
	}
	t.Setenv("TAGSUP_FROM_JSON", "from-json")
	t.Setenv("TAGSUP_FROM_ENV", "from-env")
	t.Run("added tags are read last", func(t *testing.T) {
		var actual object
		require.NoError(t, New().AddTagSupport("env").Unmarshal(&actual, []string{"TAGSUP"}))
		assert.Equal(t, "from-json", actual.F)
	})
	t.Run("overriding replaces the list", func(t *testing.T) {
		var actual object
		require.NoError(t, New().OverrideTagSupport("env").Unmarshal(&actual, []string{"TAGSUP"}))
		assert.Equal(t, "from-env", actual.F)
	})
	t.Run("overriding in a map", func(t *testing.T) {
		t.Setenv("TAGSUPMAP_WEB_PORT", "p")
		var actual map[string]struct {
			Port string `env:",omitempty"`
		}
		require.NoError(t, New().OverrideTagSupport("env").Unmarshal(&actual, []string{"TAGSUPMAP"}))
		assert.Equal(t, "p", actual["web"].Port)
	})
}

func TestUnmarshalFieldTagWithoutName(t *testing.T) {
	t.Setenv("TAGNAME_PORT", "9090")
	t.Setenv("TAGNAME_", "1")
	t.Setenv("TAGNAME_HOSTS_0", "a")
	t.Setenv("TAGNAME_A", "x")
	t.Setenv("TAGNAME_INNER_A", "y")
	type inner struct {
		A string `json:"a"`
	}
	var object struct {
		Port  int      `json:",omitempty"`
		Hosts []string `yaml:","`
		Inner inner    `json:",inline"`
	}
	require.NoError(t, Unmarshal(&object, []string{"TAGNAME"}))
	assert.Equal(t, 9090, object.Port)
	assert.Equal(t, []string{"a"}, object.Hosts)
	assert.Equal(t, inner{A: "x"}, object.Inner)
}

func TestMarshalFieldTagWithoutName(t *testing.T) {
	t.Run("with parts", func(t *testing.T) {
		t.Setenv("TAGNAME_PORT", "")
		t.Setenv("TAGNAME_", "")
		require.NoError(t, os.Unsetenv("TAGNAME_"))
		object := &struct {
			Port int `json:",omitempty"`
		}{Port: 8080}
		require.NoError(t, Marshal(object, []string{"TAGNAME"}))
		assert.Equal(t, "8080", os.Getenv("TAGNAME_PORT"))
		_, ok := os.LookupEnv("TAGNAME_")
		assert.False(t, ok)
	})
	t.Run("without parts", func(t *testing.T) {
		t.Setenv("LAMENVTAGPORT", "")
		object := &struct {
			LamenvTagPort int `json:",omitempty"`
		}{8080}
		require.NoError(t, Marshal(object, nil))
		assert.Equal(t, "8080", os.Getenv("LAMENVTAGPORT"))
	})
}

func TestUnmarshalMapFieldTagWithoutName(t *testing.T) {
	t.Setenv("TAGMAP_SERVICES_WEB_HOSTS_0", "a.example.com")
	type service struct {
		Hosts []string `json:",omitempty"`
	}
	var object struct {
		Services map[string]service `json:"services"`
	}
	require.NoError(t, Unmarshal(&object, []string{"TAGMAP"}))
	assert.Equal(t, map[string]service{"web": {Hosts: []string{"a.example.com"}}}, object.Services)
}

func TestUnmarshalTagOrder(t *testing.T) {
	t.Setenv("ORDER_FROM_JSON", "json")
	t.Setenv("ORDER_FROM_YAML", "yaml")
	t.Setenv("ORDER_FROM_MAPSTRUCTURE", "mapstructure")
	t.Setenv("ORDER_G_JSON", "json")
	t.Setenv("ORDER_G_MAPSTRUCTURE", "mapstructure")
	var object struct {
		F string `json:"from_json" yaml:"from_yaml" mapstructure:"from_mapstructure"`
		G string `json:"g_json" mapstructure:"g_mapstructure"`
	}
	require.NoError(t, Unmarshal(&object, []string{"ORDER"}))
	assert.Equal(t, "yaml", object.F)
	assert.Equal(t, "json", object.G)
}

func TestParseFieldTag(t *testing.T) {
	testSuites := []struct {
		title  string
		tag    reflect.StructTag
		result fieldTag
	}{
		{title: "no tag", tag: ``, result: fieldTag{name: "Port"}},
		{title: "empty tag", tag: `json:""`, result: fieldTag{name: "Port"}},
		{title: "comma only", tag: `yaml:","`, result: fieldTag{name: "Port"}},
		{title: "ignored", tag: `json:"-"`, result: fieldTag{name: "Port", ignored: true}},
		{title: "ignored with a comma", tag: `json:"-,"`, result: fieldTag{name: "Port", ignored: true}},
		{title: "option name used as the key", tag: `json:"squash"`, result: fieldTag{name: "squash"}},
		{title: "squash", tag: `json:",squash"`, result: fieldTag{name: "Port", inline: true}},
		{title: "inline and omitempty", tag: `json:",inline,omitempty"`, result: fieldTag{name: "Port", inline: true, omitempty: true}},
		{title: "first tag found wins", tag: `yaml:"a" json:"b"`, result: fieldTag{name: "a"}},
		{title: "first tag found wins even without a key", tag: `yaml:",omitempty" json:"b"`, result: fieldTag{name: "Port", omitempty: true}},
		{title: "spaces before an option", tag: `mapstructure:"ptr_1,  omitempty"`, result: fieldTag{name: "ptr_1", omitempty: true}},
		{title: "space before inline", tag: `mapstructure:"inner, inline"`, result: fieldTag{name: "inner", inline: true}},
		{title: "spaces after an option", tag: `json:",inline ,omitempty "`, result: fieldTag{name: "Port", inline: true, omitempty: true}},
	}
	for _, test := range testSuites {
		t.Run(test.title, func(t *testing.T) {
			field := reflect.StructField{Name: "Port", Tag: test.tag}
			assert.Equal(t, test.result, parseFieldTag(field, defaultTagSupported))
		})
	}
}

func TestMarshalFieldTagOptionsWithSpaces(t *testing.T) {
	t.Run("inline", func(t *testing.T) {
		t.Setenv("SPACESM_A", "")
		t.Setenv("SPACESM_INNER_A", "")
		require.NoError(t, os.Unsetenv("SPACESM_A"))
		require.NoError(t, os.Unsetenv("SPACESM_INNER_A"))
		object := &struct {
			Inner struct {
				A string `mapstructure:"a"`
			} `mapstructure:"inner, inline"`
		}{}
		object.Inner.A = "x"
		require.NoError(t, Marshal(object, []string{"SPACESM"}))
		assert.Equal(t, "x", os.Getenv("SPACESM_A"))
		_, ok := os.LookupEnv("SPACESM_INNER_A")
		assert.False(t, ok)
	})
	t.Run("omitempty", func(t *testing.T) {
		t.Setenv("SPACESM_N", "")
		require.NoError(t, os.Unsetenv("SPACESM_N"))
		object := &struct {
			N int `mapstructure:"n, omitempty"`
		}{}
		require.NoError(t, Marshal(object, []string{"SPACESM"}))
		_, ok := os.LookupEnv("SPACESM_N")
		assert.False(t, ok)
	})
}

func TestUnmarshalMapFieldTagOptionsWithSpaces(t *testing.T) {
	t.Setenv("SPACESMAP_M_K_A", "x")
	type value struct {
		Inner struct {
			A string `mapstructure:"a"`
		} `mapstructure:"inner, inline"`
	}
	var object struct {
		M map[string]value `mapstructure:"m"`
	}
	require.NoError(t, Unmarshal(&object, []string{"SPACESMAP"}))
	require.Contains(t, object.M, "k")
	assert.Equal(t, "x", object.M["k"].Inner.A)
}

func TestUnmarshalFieldTagOptionsWithSpaces(t *testing.T) {
	t.Run("omitempty", func(t *testing.T) {
		var object struct {
			P *struct{ X int } `mapstructure:"ptr_1,  omitempty"`
		}
		require.NoError(t, Unmarshal(&object, []string{"SPACES"}))
		assert.Nil(t, object.P)
	})
	t.Run("inline", func(t *testing.T) {
		t.Setenv("SPACES_A", "x")
		var object struct {
			Inner struct {
				A string `mapstructure:"a"`
			} `mapstructure:"inner, inline"`
		}
		require.NoError(t, Unmarshal(&object, []string{"SPACES"}))
		assert.Equal(t, "x", object.Inner.A)
	})
}

func TestUnmarshalArrayElementError(t *testing.T) {
	t.Setenv("ARRERR_A_0", "1")
	t.Setenv("ARRERR_A_1", "x")
	object := &struct{ A [2]int }{}
	assert.Error(t, Unmarshal(object, []string{"ARRERR"}))
}

func TestUnmarshalArray(t *testing.T) {
	type elem struct {
		N string `json:"n"`
	}
	testSuites := []struct {
		title  string
		env    map[string]string
		object func() any
		want   any
	}{
		{
			title: "elements",
			env:   map[string]string{"ARR_A_0": "1", "ARR_A_1": "2"},
			object: func() any {
				return &struct {
					A [2]int `json:"a"`
				}{}
			},
			want: &struct {
				A [2]int `json:"a"`
			}{A: [2]int{1, 2}},
		},
		{
			title: "in place",
			env:   map[string]string{"ARR_A_0": "1"},
			object: func() any {
				return &struct{ A [2]int }{A: [2]int{7, 8}}
			},
			want: &struct{ A [2]int }{A: [2]int{1, 8}},
		},
		{
			title: "stops at the first missing index",
			env:   map[string]string{"ARR_A_1": "2"},
			object: func() any {
				return &struct{ A [2]int }{}
			},
			want: &struct{ A [2]int }{},
		},
		{
			title: "index past the length",
			env:   map[string]string{"ARR_A_0": "1", "ARR_A_1": "2", "ARR_A_2": "3"},
			object: func() any {
				return &struct{ A [2]int }{}
			},
			want: &struct{ A [2]int }{A: [2]int{1, 2}},
		},
		{
			title: "array of struct",
			env:   map[string]string{"ARR_A_0_N": "x"},
			object: func() any {
				return &struct{ A [2]elem }{}
			},
			want: &struct{ A [2]elem }{A: [2]elem{{N: "x"}, {}}},
		},
		{
			title: "omitempty",
			env:   map[string]string{"ARR_A_0": "1"},
			object: func() any {
				return &struct {
					A [2]int `json:"a,omitempty"`
				}{}
			},
			want: &struct {
				A [2]int `json:"a,omitempty"`
			}{A: [2]int{1, 0}},
		},
		{
			title: "pointer to array",
			env:   map[string]string{"ARR_A_0": "1"},
			object: func() any {
				return &struct {
					A *[2]int `json:"a"`
				}{}
			},
			want: &struct {
				A *[2]int `json:"a"`
			}{A: &[2]int{1, 0}},
		},
		{
			title: "omitempty leaves a pointer to an array nil without a variable with an index",
			env:   map[string]string{"ARR_A": "1"},
			object: func() any {
				return &struct {
					A *[2]int `json:"a,omitempty"`
				}{}
			},
			want: &struct {
				A *[2]int `json:"a,omitempty"`
			}{},
		},
		{
			title: "zero-length array with omitempty",
			env:   map[string]string{"ARR_A_0": "1"},
			object: func() any {
				return &struct {
					A *[0]int `json:"a,omitempty"`
				}{}
			},
			want: &struct {
				A *[0]int `json:"a,omitempty"`
			}{},
		},
		{
			title: "inline array",
			env:   map[string]string{"ARR_P_0": "4", "ARR_P_1": "5", "ARR_P_B": "6"},
			object: func() any {
				return &struct {
					P proxyWithInlineArray `json:"p"`
				}{}
			},
			want: &struct {
				P proxyWithInlineArray `json:"p"`
			}{P: proxyWithInlineArray{Parts: [2]int{4, 5}, B: 6}},
		},
		{
			title: "omitempty struct with an inline array counts the variable of the first element",
			env:   map[string]string{"ARR_P_0": "4"},
			object: func() any {
				return &struct {
					P *proxyWithInlineArray `json:"p,omitempty"`
				}{}
			},
			want: &struct {
				P *proxyWithInlineArray `json:"p,omitempty"`
			}{P: &proxyWithInlineArray{Parts: [2]int{4, 0}}},
		},
		{
			title: "map of arrays",
			env:   map[string]string{"ARR_M_K_0": "1"},
			object: func() any {
				return &struct {
					M map[string][2]int `json:"m"`
				}{}
			},
			want: &struct {
				M map[string][2]int `json:"m"`
			}{M: map[string][2]int{"k": {1, 0}}},
		},
	}
	for _, test := range testSuites {
		t.Run(test.title, func(t *testing.T) {
			for name, value := range test.env {
				t.Setenv(name, value)
			}
			object := test.object()
			require.NoError(t, Unmarshal(object, []string{"ARR"}))
			assert.Equal(t, test.want, object)
		})
	}
}

func TestMarshalArray(t *testing.T) {
	type object struct {
		A [2]int
	}
	for _, name := range []string{"ARR_A", "ARR_A_0", "ARR_A_1"} {
		t.Setenv(name, "")
		require.NoError(t, os.Unsetenv(name))
	}
	require.NoError(t, Marshal(object{A: [2]int{1, 2}}, []string{"ARR"}))
	assert.Equal(t, "1", os.Getenv("ARR_A_0"))
	assert.Equal(t, "2", os.Getenv("ARR_A_1"))
	_, exist := os.LookupEnv("ARR_A")
	assert.False(t, exist)

	var got object
	require.NoError(t, Unmarshal(&got, []string{"ARR"}))
	assert.Equal(t, [2]int{1, 2}, got.A)
}

func TestMarshalArrayKinds(t *testing.T) {
	type elem struct {
		N string `json:"n"`
	}
	testSuites := []struct {
		title  string
		object any
		want   map[string]string
	}{
		{
			title:  "array of struct",
			object: struct{ H [2]elem }{H: [2]elem{{N: "a"}, {N: "b"}}},
			want:   map[string]string{"MARR_H_0_N": "a", "MARR_H_1_N": "b"},
		},
		{
			title:  "pointer to array",
			object: struct{ P *[2]int }{P: &[2]int{1, 2}},
			want:   map[string]string{"MARR_P_0": "1", "MARR_P_1": "2"},
		},
		{
			title:  "map of arrays",
			object: struct{ M map[string][2]int }{M: map[string][2]int{"k": {1, 2}}},
			want:   map[string]string{"MARR_M_K_0": "1", "MARR_M_K_1": "2"},
		},
	}
	for _, test := range testSuites {
		t.Run(test.title, func(t *testing.T) {
			for name := range test.want {
				t.Setenv(name, "")
				require.NoError(t, os.Unsetenv(name))
			}
			require.NoError(t, Marshal(test.object, []string{"MARR"}))
			for name, value := range test.want {
				assert.Equal(t, value, os.Getenv(name), name)
			}
		})
	}
}

func TestMarshalSkipsKindsNotDecoded(t *testing.T) {
	one := 1
	up := unsafe.Pointer(&one) //nolint:gosec // G103: a set unsafe.Pointer for Marshal to skip, never dereferenced.
	// A pointer to a pointer isn't one of them: every pointer is followed, see TestMarshalPointerToPointer.
	object := struct {
		C  complex128
		Ch chan int
		F  func()
		I  any
		U  uintptr
		UP unsafe.Pointer
	}{C: 1 + 2i, Ch: make(chan int), F: func() {}, I: "x", U: 1, UP: up}
	names := []string{"SKIP_C", "SKIP_CH", "SKIP_F", "SKIP_I", "SKIP_U", "SKIP_UP"}
	for _, name := range names {
		t.Setenv(name, "")
		require.NoError(t, os.Unsetenv(name))
	}
	require.NoError(t, Marshal(object, []string{"SKIP"}))
	for _, name := range names {
		_, exist := os.LookupEnv(name)
		assert.False(t, exist, name)
	}
}

type shrinkHolder struct {
	Items []shrinkItem
}

// shrinkItem's MarshalEnv empties the slice it belongs to while Marshal encodes it.
type shrinkItem struct {
	holder *shrinkHolder
}

func (s shrinkItem) MarshalEnv(_ []string) error {
	s.holder.Items = s.holder.Items[:0]
	return nil
}

func TestMarshalSliceShrunkByMarshaler(t *testing.T) {
	h := &shrinkHolder{}
	h.Items = []shrinkItem{{holder: h}, {holder: h}}
	require.NotPanics(t, func() {
		require.NoError(t, Marshal(h, []string{"SHRINK"}))
	})
	assert.Empty(t, h.Items)
}

// marshaledEnv marshals object with the given prefix, and returns the environment variables it sets.
// The variables starting with the prefix are unset before, and restored after the test.
func marshaledEnv(t *testing.T, object any, prefix string) map[string]string {
	t.Helper()
	withPrefix := func() map[string]string {
		env := map[string]string{}
		for _, variable := range os.Environ() {
			name, value, _ := strings.Cut(variable, "=")
			if strings.HasPrefix(name, prefix+"_") {
				env[name] = value
			}
		}
		return env
	}
	for name := range withPrefix() {
		t.Setenv(name, "")
		require.NoError(t, os.Unsetenv(name))
	}
	t.Cleanup(func() {
		for name := range withPrefix() {
			assert.NoError(t, os.Unsetenv(name))
		}
	})
	var err error
	require.NotPanics(t, func() { err = Marshal(object, []string{prefix}) })
	require.NoError(t, err)
	return withPrefix()
}

// omitField holds a field with the option omitempty, written as <prefix>_F.
type omitField[T any] struct {
	F T `json:"f,omitempty"`
}

// level is set at 0: its method IsZero reports only a negative Value as unset.
type level struct {
	Value int `json:"value"`
}

func (l level) IsZero() bool {
	return l.Value < 0
}

// levelByPointer is a level whose method IsZero has a pointer receiver.
type levelByPointer struct {
	Value int `json:"value"`
}

func (l *levelByPointer) IsZero() bool {
	return l.Value < 0
}

// alwaysSet is never zero for its method IsZero, which has a pointer receiver, even through a nil pointer.
type alwaysSet struct{}

func (*alwaysSet) IsZero() bool {
	return false
}

// TLSConfig is unset without a certificate.
type TLSConfig struct {
	Cert string `json:"cert"`
}

func (c TLSConfig) IsZero() bool {
	return c.Cert == ""
}

// tlsServer gets the method IsZero of its embedded TLSConfig, which ignores the port.
type tlsServer struct {
	TLSConfig `json:",inline"`
	Port      int `json:"port"`
}

// stamp gets the methods IsZero and MarshalText of time.Time through its embedded pointer,
// so they panic when the pointer is nil.
type stamp struct {
	*time.Time
}

// taggedStamp is a stamp with an unexported field, so it isn't the zero value when only that field is set.
type taggedStamp struct {
	*time.Time
	note string
}

// zeroChecker declares IsZero, so a struct embedding it gets that method.
type zeroChecker interface {
	IsZero() bool
}

// namedChecker gets the method IsZero of its embedded zeroChecker, which panics when the interface is nil.
type namedChecker struct {
	zeroChecker
	Name string `json:"name"`
}

// textVersion has only unexported fields, which its method MarshalText writes, like 1.2.
type textVersion struct {
	major, minor int
}

func (v *textVersion) MarshalText() ([]byte, error) {
	return []byte(fmt.Sprintf("%d.%d", v.major, v.minor)), nil
}

// envVersion has only unexported fields, which its method MarshalEnv writes, like 1.2.
type envVersion struct {
	major, minor int
}

func (v envVersion) MarshalEnv(parts []string) error {
	return os.Setenv(strings.ToUpper(strings.Join(parts, "_")), fmt.Sprintf("%d.%d", v.major, v.minor))
}

func TestMarshalOmitemptyWithIsZero(t *testing.T) {
	at := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	addr := netip.MustParseAddr("10.0.0.1")
	type timeHolder struct {
		T time.Time `json:"t"`
	}
	type interfaceHolder struct {
		I any `json:"i"`
		N int `json:"n"`
	}
	type pointerHolder struct {
		P *alwaysSet `json:"p"`
		N int        `json:"n"`
	}
	type stampHolder struct {
		S stamp `json:"s"`
	}
	for _, tc := range []struct {
		name     string
		input    any
		expected map[string]string
	}{
		{name: "time set", input: omitField[time.Time]{F: at}, expected: map[string]string{"OMIT_F": "2024-01-02T03:04:05Z"}},
		{name: "zero time", input: omitField[time.Time]{}, expected: map[string]string{}},
		{
			name:     "zero time in another location",
			input:    omitField[time.Time]{F: time.Time{}.In(time.FixedZone("UTC+1", 3600))},
			expected: map[string]string{},
		},
		{name: "nil pointer", input: omitField[*time.Time]{}, expected: map[string]string{}},
		{name: "pointer to a time set", input: omitField[*time.Time]{F: &at}, expected: map[string]string{"OMIT_F": "2024-01-02T03:04:05Z"}},
		{name: "pointer to a zero time", input: omitField[*time.Time]{F: &time.Time{}}, expected: map[string]string{}},
		{
			name:     "struct holding a time set",
			input:    omitField[timeHolder]{F: timeHolder{T: at}},
			expected: map[string]string{"OMIT_F_T": "2024-01-02T03:04:05Z"},
		},
		{name: "struct holding a zero time", input: omitField[timeHolder]{}, expected: map[string]string{}},
		{name: "struct holding a nil interface", input: omitField[interfaceHolder]{}, expected: map[string]string{}},
		{
			name:     "struct holding an interface holding a nil pointer to a time",
			input:    omitField[interfaceHolder]{F: interfaceHolder{I: (*time.Time)(nil)}},
			expected: map[string]string{},
		},
		{
			name:     "struct holding an interface holding a nil pointer to an int",
			input:    omitField[interfaceHolder]{F: interfaceHolder{I: (*int)(nil)}},
			expected: map[string]string{},
		},
		{
			name:     "struct holding a nil pointer whose IsZero returns false",
			input:    omitField[pointerHolder]{},
			expected: map[string]string{},
		},
		{
			name:     "struct holding an interface holding a nil pointer whose IsZero returns false",
			input:    omitField[interfaceHolder]{F: interfaceHolder{I: (*alwaysSet)(nil)}},
			expected: map[string]string{},
		},
		{
			name:     "struct holding an interface holding a value",
			input:    omitField[interfaceHolder]{F: interfaceHolder{I: 0}},
			expected: map[string]string{"OMIT_F_N": "0"},
		},
		{name: "IsZero false with zero fields", input: omitField[level]{}, expected: map[string]string{"OMIT_F_VALUE": "0"}},
		{name: "IsZero true with a field set", input: omitField[level]{F: level{Value: -1}}, expected: map[string]string{}},
		{
			name:     "IsZero with a pointer receiver false",
			input:    omitField[levelByPointer]{},
			expected: map[string]string{"OMIT_F_VALUE": "0"},
		},
		{
			name:     "IsZero with a pointer receiver true",
			input:    omitField[levelByPointer]{F: levelByPointer{Value: -1}},
			expected: map[string]string{},
		},
		{
			name:     "IsZero with a pointer receiver false, object passed by pointer",
			input:    &omitField[levelByPointer]{},
			expected: map[string]string{"OMIT_F_VALUE": "0"},
		},
		{
			name:     "IsZero with a pointer receiver true, object passed by pointer",
			input:    &omitField[levelByPointer]{F: levelByPointer{Value: -1}},
			expected: map[string]string{},
		},
		{
			name:     "IsZero promoted from an embedded field true, another field set",
			input:    omitField[tlsServer]{F: tlsServer{Port: 8080}},
			expected: map[string]string{},
		},
		{
			name:     "IsZero promoted from an embedded field false",
			input:    omitField[tlsServer]{F: tlsServer{TLSConfig: TLSConfig{Cert: "c"}, Port: 8080}},
			expected: map[string]string{"OMIT_F_CERT": "c", "OMIT_F_PORT": "8080"},
		},
		{name: "embedded nil pointer to a time", input: omitField[stamp]{}, expected: map[string]string{}},
		{
			name:     "embedded pointer to a time set",
			input:    omitField[stamp]{F: stamp{Time: &at}},
			expected: map[string]string{"OMIT_F": "2024-01-02T03:04:05Z"},
		},
		{
			name:     "embedded nil pointer to a time, in a struct",
			input:    omitField[stampHolder]{},
			expected: map[string]string{},
		},
		{
			name:     "embedded nil pointer to a time, an unexported field set",
			input:    omitField[taggedStamp]{F: taggedStamp{note: "x"}},
			expected: map[string]string{},
		},
		{
			name:     "embedded nil interface declaring IsZero, another field set",
			input:    omitField[namedChecker]{F: namedChecker{Name: "x"}},
			expected: map[string]string{"OMIT_F_NAME": "x"},
		},
		{name: "netip.Addr set", input: omitField[netip.Addr]{F: addr}, expected: map[string]string{"OMIT_F": "10.0.0.1"}},
		{name: "zero netip.Addr", input: omitField[netip.Addr]{}, expected: map[string]string{}},
		{
			name:     "MarshalText with unexported fields set",
			input:    omitField[textVersion]{F: textVersion{major: 1, minor: 2}},
			expected: map[string]string{"OMIT_F": "1.2"},
		},
		{name: "zero MarshalText with unexported fields", input: omitField[textVersion]{}, expected: map[string]string{}},
		{
			name:     "MarshalEnv with unexported fields set",
			input:    omitField[envVersion]{F: envVersion{major: 1, minor: 2}},
			expected: map[string]string{"OMIT_F": "1.2"},
		},
		{name: "zero MarshalEnv with unexported fields", input: omitField[envVersion]{}, expected: map[string]string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expected, marshaledEnv(t, tc.input, "OMIT"))
		})
	}
}

// hiddenPoint has only unexported fields.
type hiddenPoint struct {
	x, y int
}

// pointPair is written by its method MarshalText, like 1,2 3,4, while its elements have no exported field.
type pointPair [2]hiddenPoint

func (p pointPair) MarshalText() ([]byte, error) {
	return []byte(fmt.Sprintf("%d,%d %d,%d", p[0].x, p[0].y, p[1].x, p[1].y)), nil
}

// panickyPair is a pointPair whose method IsZero panics, written by its method MarshalText with a pointer receiver.
type panickyPair [2]hiddenPoint

func (panickyPair) IsZero() bool {
	panic("IsZero of panickyPair")
}

func (p *panickyPair) MarshalText() ([]byte, error) {
	return pointPair(*p).MarshalText()
}

func TestMarshalOmitemptyArray(t *testing.T) {
	at := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	first := netip.MustParseAddr("10.0.0.1")
	second := netip.MustParseAddr("10.0.0.2")
	type arrayHolder struct {
		A [2]int `json:"a"`
	}
	type interfaceArrayHolder struct {
		I [1]any `json:"i"`
		N int    `json:"n"`
	}
	for _, tc := range []struct {
		name     string
		input    any
		expected map[string]string
	}{
		{name: "zero array", input: omitField[[2]int]{}, expected: map[string]string{}},
		{
			name:     "array with a non zero element",
			input:    omitField[[2]int]{F: [2]int{0, 3}},
			expected: map[string]string{"OMITARR_F_0": "0", "OMITARR_F_1": "3"},
		},
		{name: "struct holding a zero array", input: omitField[arrayHolder]{}, expected: map[string]string{}},
		{
			name:     "array of times set",
			input:    omitField[[1]time.Time]{F: [1]time.Time{at}},
			expected: map[string]string{"OMITARR_F_0": "2024-01-02T03:04:05Z"},
		},
		{name: "array of zero times", input: omitField[[1]time.Time]{}, expected: map[string]string{}},
		{
			name:     "struct holding an array of an interface holding a nil pointer",
			input:    omitField[interfaceArrayHolder]{F: interfaceArrayHolder{I: [1]any{(*int)(nil)}}},
			expected: map[string]string{},
		},
		{
			name:     "array of netip.Addr set",
			input:    omitField[[2]netip.Addr]{F: [2]netip.Addr{first, second}},
			expected: map[string]string{"OMITARR_F_0": "10.0.0.1", "OMITARR_F_1": "10.0.0.2"},
		},
		{name: "array of zero netip.Addr", input: omitField[[2]netip.Addr]{}, expected: map[string]string{}},
		{
			name:     "array written by MarshalText set, its elements with unexported fields",
			input:    omitField[pointPair]{F: pointPair{{x: 1, y: 2}, {x: 3, y: 4}}},
			expected: map[string]string{"OMITARR_F": "1,2 3,4"},
		},
		{name: "zero array written by MarshalText", input: omitField[pointPair]{}, expected: map[string]string{}},
		{
			// After the panic, the elements are checked one by one, and they have no exported field.
			name:     "array written by MarshalText whose IsZero panics, its elements with unexported fields",
			input:    omitField[panickyPair]{F: panickyPair{{x: 1, y: 2}, {x: 3, y: 4}}},
			expected: map[string]string{},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expected, marshaledEnv(t, tc.input, "OMITARR"))
		})
	}
}

type cyclePointerNode struct {
	Name  string
	Peers [1]*cyclePointerNode
}

type cycleNext struct {
	Name string
	Next *cycleNext
}

type cycleSlice []cycleSlice

type cycleMap map[string]cycleMap

func TestMarshalCycle(t *testing.T) {
	selfPointer := &cyclePointerNode{Name: "n"}
	selfPointer.Peers[0] = selfPointer
	selfNext := &cycleNext{Name: "n"}
	selfNext.Next = selfNext
	selfSlice := make(cycleSlice, 1)
	selfSlice[0] = selfSlice
	selfMap := cycleMap{}
	selfMap["a"] = selfMap

	tests := []struct {
		title   string
		object  any
		message string
	}{
		{
			title:   "pointer through an array of pointers",
			object:  selfPointer,
			message: "lamenv: unsupported value: encountered a cycle via *lamenv.cyclePointerNode",
		},
		{
			title:   "pointer",
			object:  selfNext,
			message: "lamenv: unsupported value: encountered a cycle via *lamenv.cycleNext",
		},
		{
			title:   "slice",
			object:  &struct{ S cycleSlice }{S: selfSlice},
			message: "lamenv: unsupported value: encountered a cycle via lamenv.cycleSlice",
		},
		{
			title:   "map",
			object:  selfMap,
			message: "lamenv: unsupported value: encountered a cycle via lamenv.cycleMap",
		},
	}
	for _, test := range tests {
		t.Run(test.title, func(t *testing.T) {
			// The rows of a pointer write MCYC_NAME before they meet the cycle. t.Setenv restores it when the subtest
			// ends, and os.Unsetenv leaves it unset until then.
			t.Setenv("MCYC_NAME", "")
			require.NoError(t, os.Unsetenv("MCYC_NAME"))
			err := Marshal(test.object, []string{"MCYC"})
			var unsupported *UnsupportedValueError
			require.ErrorAs(t, err, &unsupported)
			assert.Equal(t, test.message, err.Error())
			assert.True(t, strings.HasPrefix(err.Error(), "lamenv: unsupported value: encountered a cycle via "))
			assert.True(t, unsupported.Value.IsValid())
		})
	}
}

func TestMarshalSharedValueIsNotACycle(t *testing.T) {
	type pair struct{ A, B *int }
	type withFirst struct {
		First int
		Ptr   *int
	}
	type item struct {
		Name string
		Sub  []item
	}
	one := 1
	w := &withFirst{First: 5}
	w.Ptr = &w.First
	items := []item{{Name: "x"}, {Name: "y"}}
	// items[1].Sub is a shorter slice of the array of items: it has the same address and the same type,
	// but another length, so it is another value.
	items[1].Sub = items[:1]

	tests := []struct {
		title    string
		object   any
		expected map[string]string
	}{
		{
			title:    "pointer held by two fields",
			object:   &pair{A: &one, B: &one},
			expected: map[string]string{"MSVC_A": "1", "MSVC_B": "1"},
		},
		{
			title:    "pointer to a struct next to a pointer to its first field",
			object:   w,
			expected: map[string]string{"MSVC_FIRST": "5", "MSVC_PTR": "5"},
		},
		{
			title:  "slice holding a shorter slice of its own array",
			object: &struct{ L []item }{L: items},
			expected: map[string]string{
				"MSVC_L_0_NAME":       "x",
				"MSVC_L_1_NAME":       "y",
				"MSVC_L_1_SUB_0_NAME": "x",
			},
		},
	}
	for _, test := range tests {
		t.Run(test.title, func(t *testing.T) {
			// marshaledEnv requires no error.
			assert.Equal(t, test.expected, marshaledEnv(t, test.object, "MSVC"))
		})
	}
}

func TestUnmarshalPointerToPointer(t *testing.T) {
	tests := []struct {
		title    string
		env      map[string]string
		object   any
		expected any
	}{
		{
			title:    "field pointing to a pointer",
			env:      map[string]string{"PTP_P": "2"},
			object:   &struct{ P **int }{},
			expected: &struct{ P **int }{P: new(new(2))},
		},
		{
			title:    "field of three pointers",
			env:      map[string]string{"PTP_S": "text"},
			object:   &struct{ S ***string }{},
			expected: &struct{ S ***string }{S: new(new(new("text")))},
		},
		{
			// new(**int) is &p, for var p **int.
			title:    "object pointing to a pointer",
			env:      map[string]string{"PTP": "3"},
			object:   new(**int),
			expected: new(new(new(3))),
		},
		{
			title:    "map of pointers to a pointer",
			env:      map[string]string{"PTP_LIMITS_CPU": "2"},
			object:   &struct{ Limits map[string]**int }{},
			expected: &struct{ Limits map[string]**int }{Limits: map[string]**int{"cpu": new(new(2))}},
		},
		{
			// valueString reads PTP_U_VALUE, and not PTP_U: its value shows that its method UnmarshalEnv is called.
			title:    "field pointing to a pointer to a type implementing Unmarshaler",
			env:      map[string]string{"PTP_U_VALUE": "v"},
			object:   &struct{ U **valueString }{},
			expected: &struct{ U **valueString }{U: new(new(valueString("v")))},
		},
	}
	for _, test := range tests {
		t.Run(test.title, func(t *testing.T) {
			for name, value := range test.env {
				t.Setenv(name, value)
			}
			require.NoError(t, Unmarshal(test.object, []string{"PTP"}))
			assert.Equal(t, test.expected, test.object)
		})
	}
}

// mutualPointerA and mutualPointerB point to each other. Unlike selfPointer, they can't be declared in a function,
// since a type declared in a function can't refer to a type declared after it.
type (
	mutualPointerA *mutualPointerB
	mutualPointerB *mutualPointerA
)

func TestUnmarshalPointerToItself(t *testing.T) {
	// selfPointer can only point to itself.
	type selfPointer *selfPointer
	tests := []struct {
		title    string
		env      map[string]string
		object   any
		expected any
	}{
		{
			// nothing is read into S, and nothing is allocated for it.
			title:    "field",
			env:      map[string]string{"PTI_S": "1"},
			object:   &struct{ S selfPointer }{},
			expected: &struct{ S selfPointer }{},
		},
		{
			// the parser gives no path to a selfPointer, so no key is found.
			title:    "map",
			env:      map[string]string{"PTI_K": "1"},
			object:   &map[string]selfPointer{},
			expected: &map[string]selfPointer{},
		},
		{
			// like a missing index, an element that isn't decoded ends the slice.
			title:    "slice",
			env:      map[string]string{"PTI_L_0": "1"},
			object:   &struct{ L []selfPointer }{},
			expected: &struct{ L []selfPointer }{},
		},
		{
			// the chain of a mutualPointerA comes back to it through a mutualPointerB: nothing is read into A.
			title:    "field of mutual pointer types",
			env:      map[string]string{"PTI_A": "1"},
			object:   &struct{ A mutualPointerA }{},
			expected: &struct{ A mutualPointerA }{},
		},
		{
			title:    "map of mutual pointer types",
			env:      map[string]string{"PTI_K": "1"},
			object:   &map[string]mutualPointerA{},
			expected: &map[string]mutualPointerA{},
		},
	}
	for _, test := range tests {
		t.Run(test.title, func(t *testing.T) {
			for name, value := range test.env {
				t.Setenv(name, value)
			}
			require.NoError(t, Unmarshal(test.object, []string{"PTI"}))
			assert.Equal(t, test.expected, test.object)
		})
	}
}

func TestMarshalPointerToPointer(t *testing.T) {
	tests := []struct {
		title    string
		object   any
		expected map[string]string
	}{
		{
			title:    "field pointing to a pointer",
			object:   struct{ P **int }{P: new(new(2))},
			expected: map[string]string{"PTP_P": "2"},
		},
		{
			// omitempty only omits a nil P. Marshal follows P, and writes nothing when it meets the nil pointer.
			title: "field with omitempty pointing to a nil pointer",
			object: struct {
				P **int `json:"p,omitempty"`
			}{P: new(*int)},
			expected: map[string]string{},
		},
	}
	for _, test := range tests {
		t.Run(test.title, func(t *testing.T) {
			assert.Equal(t, test.expected, marshaledEnv(t, test.object, "PTP"))
		})
	}
}

func TestMarshalPointerToItself(t *testing.T) {
	// selfPointer can only point to itself.
	type selfPointer *selfPointer
	var p selfPointer
	p = &p
	var a mutualPointerA
	var b mutualPointerB
	a = &b
	b = &a
	tests := []struct {
		title   string
		object  any
		message string
	}{
		{
			title:   "pointer",
			object:  p,
			message: "lamenv: unsupported value: encountered a cycle via lamenv.selfPointer",
		},
		{
			title:   "field",
			object:  struct{ S selfPointer }{S: p},
			message: "lamenv: unsupported value: encountered a cycle via lamenv.selfPointer",
		},
		{
			// a points to b, which points back to a.
			title:   "mutual pointer types",
			object:  a,
			message: "lamenv: unsupported value: encountered a cycle via lamenv.mutualPointerA",
		},
	}
	for _, test := range tests {
		t.Run(test.title, func(t *testing.T) {
			err := Marshal(test.object, []string{"PTI"})
			var unsupported *UnsupportedValueError
			require.ErrorAs(t, err, &unsupported)
			assert.Equal(t, test.message, err.Error())
		})
	}
}
