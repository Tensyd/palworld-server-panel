package gameini

import (
	"strings"
	"testing"
)

func TestDocumentRoundTrip(t *testing.T) {
	doc, err := Parse(`[Game]
OptionSettings=(ServerDescription="RCONPort=12, smile (:)",PublicPort=8211,Nested=(One=1,Two=2),AdminPassword="old",)
[Other]
X=1
`)
	if err != nil {
		t.Fatal(err)
	}
	input := `新世界 "demo", C:\game(1)`
	if _, err = doc.Apply(map[string]any{
		"ServerName": input, "ServerPlayerMaxNum": "12.0", "ExpRate": 1.5, "RandomizerType": "Region",
		"CrossplayPlatforms": "Steam, PS5", "DenyTechnologyList": "PALBOX, RepairBench",
	}); err != nil {
		t.Fatal(err)
	}
	saved, err := Parse(doc.String())
	if err != nil {
		t.Fatal(err)
	}
	if Unquote(saved.Values["ServerName"]) != input || saved.Values["Nested"] != "(One=1,Two=2)" ||
		saved.Values["ServerDescription"] != `"RCONPort=12, smile (:)"` || !strings.Contains(saved.String(), "[Other]") {
		t.Fatal(saved.String())
	}
	if saved.Values["CrossplayPlatforms"] != "(Steam,PS5)" || saved.Values["DenyTechnologyList"] != `("PALBOX","RepairBench")` {
		t.Fatal("INI arrays must retain their tuple syntax")
	}
	if changes, err := saved.Apply(map[string]any{"DenyTechnologyList": saved.Values["DenyTechnologyList"]}); err != nil || len(changes) != 0 {
		t.Fatal("array changed when saving the same value", changes, err)
	}
	if _, exists := saved.Public()["AdminPassword"]; exists {
		t.Fatal("deployment password exposed")
	}
}

func TestSettingsValidateBeforeMutating(t *testing.T) {
	doc, _ := Parse("OptionSettings=(ServerName=\"unchanged\")")
	for key, value := range map[string]any{
		"AdminPassword": "bad", "PublicPort": 9000, "RCONEnabled": "False", "ServerPlayerMaxNum": "2.5",
		"CrossplayPlatforms": "()", "FishingDifficultyRate": "1.1", "LogFormatType": "xml",
		"DenyTechnologyList": "item),Extra=True", "MaxBuildingLimitNumPerPlayer": "-1",
		"BaseCampWorkerMaxNum": "51", "BaseCampMaxNumInGuild": "513", "ServerReplicatePawnCullDistance": 4999.0,
		"ServerDescription": "broken\nline", "RandomizerType": "bad", "ExpRate": "NaN", "Unknown": "key",
	} {
		t.Run(key, func(t *testing.T) {
			if _, err := doc.Apply(map[string]any{key: value, "ServerName": "modified"}); err == nil {
				t.Error("accepted invalid setting")
			}
			if doc.Values["ServerName"] != `"unchanged"` {
				t.Error("partially applied invalid change")
			}
		})
	}
	if _, err := Parse(`OptionSettings=(ServerName="unclosed)`); err == nil {
		t.Fatal("accepted unclosed string")
	}
}
