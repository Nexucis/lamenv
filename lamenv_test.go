package lamenv

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

var (
	duration3h    = 3 * time.Hour
	durationEmpty = time.Duration(0)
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
	Z        interface{}                   `json:"z"`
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
		for i := 0; i < n; i++ {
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
		Z     interface{}        `json:"z"`
		M     map[string]mapNode `json:"m"`
	}
	// mapAndField leads to the same prefix through the field M with the key "k", and through the field M_K.
	type mapAndField struct {
		M     map[string]mapAndField `json:"m"`
		MK    *mapAndField           `json:"m_k"`
		Value string                 `json:"value"`
		Z     interface{}            `json:"z"`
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
		Z  interface{}      `json:"z"`
	}
	// selfPointer can only point to itself.
	type selfPointer *selfPointer
	// selfSlice can only contain itself.
	type selfSlice []selfSlice
	// selfPointerSlice can only contain pointers to itself.
	type selfPointerSlice []*selfPointerSlice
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
		Any       interface{}   `json:"any,inline"`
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
		config interface{}
		env    map[string]string
		result interface{}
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
				// only one pointer is followed, so the variable is read like a leaf.
				"REC_M_K": "1",
			},
			result: &struct {
				M map[string]selfPointer `json:"m"`
			}{
				M: map[string]selfPointer{"k": new(selfPointer)},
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
			assert.NoError(t, err)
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
	assert.EqualError(t, l.Unmarshal(&concatNode{}, []string{"ERR"}),
		"the environment variables starting with ERR_A_A can be read through several fields of lamenv.concatNode: 'A.A' and 'AA'")
	// the state of the decoding is restored after an error, so that the same Lamenv can decode the type again.
	c := &concatNode{}
	assert.NoError(t, l.Unmarshal(c, []string{"REC"}))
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
	assert.NoError(t, l.Unmarshal(list, []string{"REC"}))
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
			config: &struct {
				A time.Duration
				B *time.Duration
				C time.Duration
				D *time.Duration
				E time.Duration  `mapstructure:"e,omitempty"`
				F *time.Duration `mapstructure:"f,omitempty"`
			}{},
			env: map[string]string{
				"A": "60s",
				"B": "3h",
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
				F: &durationEmpty,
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
