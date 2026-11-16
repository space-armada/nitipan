package cli

import "testing"

type fenceKeyTest struct {
	Name string
	Key  string
	Want string
	Fail bool
}

var fenceKeyTests = []fenceKeyTest{
	{Name: "root and encoded path", Key: rootKey + "/src", Want: "refs/nitipan/fence/" + rootKey + "/src"},
	{Name: "full ref name", Key: "refs/nitipan/fence/" + rootKey + "/src", Want: "refs/nitipan/fence/" + rootKey + "/src"},
	{Name: "repo name", Key: "repo:" + rootKey + "#src/app", Want: "refs/nitipan/fence/" + rootKey + "/src%2Fapp"},
	{Name: "repo name of the whole repo", Key: "repo:" + rootKey + "#", Want: "refs/nitipan/fence/" + rootKey + "/%00"},
	{Name: "not canonical", Key: rootKey + "/Src", Fail: true},
	{Name: "no root", Key: "src", Fail: true},
}

const rootKey = "1111111111111111111111111111111111111111"

func TestAMergedHistoryRepoNameMapsToTheFirstParentRoot(t *testing.T) {
	const second = "2222222222222222222222222222222222222222"

	first := func(typed string) string {
		if typed == second {
			return rootKey
		}

		return typed
	}

	got, err := fenceRefOf("repo:"+second+"#src", first)
	if err != nil || got != "refs/nitipan/fence/"+rootKey+"/src" {
		t.Fatalf("fenceRefOf = %q, %v", got, err)
	}
}

func TestFenceDeleteReadsTheKeyTheUserTypes(t *testing.T) {
	for _, test := range fenceKeyTests {
		t.Run(test.Name, func(t *testing.T) {
			got, err := fenceRefOf(test.Key, nil)
			if (err != nil) != test.Fail || got != test.Want && !test.Fail {
				t.Fatalf("fenceRefOf(%q) = %q, %v", test.Key, got, err)
			}
		})
	}
}
