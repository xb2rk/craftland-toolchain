package antlr

import "testing"

func TestSingleViableConfigAltMatchesSubsets(t *testing.T) {
	first := NewBaseATNState()
	first.SetStateNumber(10)
	second := NewBaseATNState()
	second.SetStateNumber(12)
	empty := BasePredictionContextEMPTY
	nested := SingletonBasePredictionContextCreate(empty, 18)
	for _, test := range []struct {
		name    string
		configs []ATNConfig
		want    int
	}{
		{name: "empty", want: ATNInvalidAltNumber},
		{name: "shared minimum", configs: []ATNConfig{
			NewBaseATNConfig6(first, 4, empty), NewBaseATNConfig6(first, 2, empty),
			NewBaseATNConfig6(second, 3, empty), NewBaseATNConfig6(second, 2, empty),
		}, want: 2},
		{name: "different state minima", configs: []ATNConfig{
			NewBaseATNConfig6(first, 3, empty), NewBaseATNConfig6(first, 1, empty),
			NewBaseATNConfig6(second, 3, empty), NewBaseATNConfig6(second, 2, empty),
		}, want: ATNInvalidAltNumber},
		{name: "different context minima", configs: []ATNConfig{
			NewBaseATNConfig6(first, 1, empty), NewBaseATNConfig6(first, 2, nested),
		}, want: ATNInvalidAltNumber},
	} {
		t.Run(test.name, func(t *testing.T) {
			configs := NewBaseATNConfigSet(true)
			configs.AddAll(test.configs)
			subsets := PredictionModegetConflictingAltSubsets(configs)
			if got, baseline := singleViableConfigAlt(configs), PredictionModegetSingleViableAlt(subsets); got != test.want || baseline != test.want {
				t.Fatalf("minimums=%d, subsets=%d, want %d", got, baseline, test.want)
			}
		})
	}
}

func TestFullContextConfigurationsRemainValidAfterPrediction(t *testing.T) {
	parser := ParserATNSimulator{fullContextConfigs: []BaseATNConfig{}}
	saved := make([]*BaseATNConfig, 384)
	for i := range saved {
		saved[i] = parser.allocateConfig(BaseATNConfig{alt: i + 1})
	}
	parser.fullContextConfigs = []BaseATNConfig{}
	for range saved {
		parser.allocateConfig(BaseATNConfig{alt: 1000})
	}
	for i, config := range saved {
		if config.alt != i+1 {
			t.Fatalf("prior configuration %d changed to %d", i+1, config.alt)
		}
	}
}
