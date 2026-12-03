package tree

// PermEdit is a permission change requested for a node's staged copy.
type PermEdit struct {
	Owner string `yaml:"owner,omitempty"`
	Group string `yaml:"group,omitempty"`
}

// Empty reports whether the edit changes nothing.
func (p *PermEdit) Empty() bool { return p == nil || (p.Owner == "" && p.Group == "") }

func (p *PermEdit) String() string { return p.Owner + ":" + p.Group }
