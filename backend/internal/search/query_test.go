package search

import (
	"net/url"
	"reflect"
	"testing"
)

func TestAliases(t *testing.T) {
	fields := map[int64]string{1: "tag_ids", 2: "custom_ids", 3: "whisparr_tag_ids"}
	short, _ := url.ParseQuery("tag=1&tag=2&exclude=3&performer=4&performer=5&studio=6&height=2160&favorite=1&unseen=1&pictures=1&tag_mode=OR")
	long, _ := url.ParseQuery("include_tags=1,2&exclude_tags=3&performers=4,5&studios=6&resolution=4K&favorites_only=true&unwatched_only=true&has_pictures=true&tag_mode=or")
	a, e := Parse(short, fields)
	if e != nil {
		t.Fatal(e)
	}
	b, e := Parse(long, fields)
	if e != nil || !reflect.DeepEqual(a, b) {
		t.Fatal(a, b, e)
	}
}
