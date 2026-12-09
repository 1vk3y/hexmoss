package growth

import "strings"

// Nutrients tracks the 5-dimensional AI Agent feeding nutrients that drive
// companion growth, egg incubation flavor, and future branching evolutions.
type Nutrients struct {
	Compute int `json:"compute"` // 算力 / Compute: thinking, turns, context window usage
	Craft   int `json:"craft"`   // 工具 / Craft: tool calls & active coding pulses
	Swarm   int `json:"swarm"`   // 协作 / Swarm: parallel subagent orchestration
	Grit    int `json:"grit"`    // 韧性 / Grit: approval reviews & error recoveries
	Night   int `json:"night"`   // 夜行 / Night: late-night (00:00-05:00) & multi-CLI coding
}

// NutrientSpec documents one nutrient dimension with concise bilingual names.
type NutrientSpec struct {
	Key     string
	TitleZH string
	TitleEN string
	Label   string
	Hint    string
}

// AllNutrientSpecs returns all 5 feeding nutrients in canonical display order.
func AllNutrientSpecs() []NutrientSpec {
	return []NutrientSpec{
		{Key: "compute", TitleZH: "算力", TitleEN: "Compute", Label: "算力 / Compute", Hint: "思考轮次与上下文消耗"},
		{Key: "craft", TitleZH: "工具", TitleEN: "Craft", Label: "工具 / Craft", Hint: "高频代码编辑与工具调用"},
		{Key: "swarm", TitleZH: "协作", TitleEN: "Swarm", Label: "协作 / Swarm", Hint: "多子代理并行编排"},
		{Key: "grit", TitleZH: "韧性", TitleEN: "Grit", Label: "韧性 / Grit", Hint: "人工审批与报错修复"},
		{Key: "night", TitleZH: "夜行", TitleEN: "Night", Label: "夜行 / Night", Hint: "深夜编码与多 CLI 混用"},
	}
}

// NutrientLabel returns the concise bilingual label for a nutrient key.
func NutrientLabel(key string) string {
	k := strings.ToLower(strings.TrimSpace(key))
	for _, s := range AllNutrientSpecs() {
		if s.Key == k {
			return s.Label
		}
	}
	return key
}

// Add merges delta into n.
func (n *Nutrients) Add(delta Nutrients) {
	if n == nil {
		return
	}
	n.Compute += delta.Compute
	n.Craft += delta.Craft
	n.Swarm += delta.Swarm
	n.Grit += delta.Grit
	n.Night += delta.Night
}

// Total returns the sum across all 5 nutrient dimensions.
func (n Nutrients) Total() int {
	return n.Compute + n.Craft + n.Swarm + n.Grit + n.Night
}

// Get returns the value for a single nutrient key.
func (n Nutrients) Get(key string) int {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "compute":
		return n.Compute
	case "craft":
		return n.Craft
	case "swarm":
		return n.Swarm
	case "grit":
		return n.Grit
	case "night":
		return n.Night
	default:
		return 0
	}
}

// Dominant returns the nutrient key with the highest accumulated value.
func (n Nutrients) Dominant() (string, int) {
	bestKey := "compute"
	bestVal := n.Compute
	for _, pair := range []struct {
		k string
		v int
	}{
		{"craft", n.Craft},
		{"swarm", n.Swarm},
		{"grit", n.Grit},
		{"night", n.Night},
	} {
		if pair.v > bestVal {
			bestKey = pair.k
			bestVal = pair.v
		}
	}
	return bestKey, bestVal
}

// AllAtLeast reports whether every one of the 5 nutrient dimensions is >= threshold.
func (n Nutrients) AllAtLeast(threshold int) bool {
	return n.Compute >= threshold &&
		n.Craft >= threshold &&
		n.Swarm >= threshold &&
		n.Grit >= threshold &&
		n.Night >= threshold
}
