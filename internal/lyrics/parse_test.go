package lyrics

import (
	"reflect"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name string
		body string
		want Doc
	}{
		{
			name: "plain text keeps stanza breaks and drops surrounding blank lines",
			body: "\n\nline one\nline two\n\nline three\n\n\n",
			want: Doc{Lines: []Line{{Text: "line one"}, {Text: "line two"}, {Text: ""}, {Text: "line three"}}},
		},
		{
			name: "title line is consumed",
			body: "Title: Hey Jude\nHey Jude",
			want: Doc{Title: "Hey Jude", Lines: []Line{{Text: "Hey Jude"}}},
		},
		{
			name: "title after content is a lyric line",
			body: "intro\nTitle: not a title",
			want: Doc{Lines: []Line{{Text: "intro"}, {Text: "Title: not a title"}}},
		},
		{
			name: "markers colour following lines until reset",
			body: "@Anna\nfirst\n\nsecond\n@Anna + Ben:\nduet\n@all\nchoir",
			want: Doc{Lines: []Line{
				{Text: "first", Singers: []string{"Anna"}},
				{Text: ""},
				{Text: "second", Singers: []string{"Anna"}},
				{Text: "duet", Singers: []string{"Anna", "Ben"}},
				{Text: "choir"},
			}},
		},
		{
			name: "at sign inside a lyric line is not a marker",
			body: "@Anna sings this\nmail me @ home",
			want: Doc{Lines: []Line{{Text: "@Anna sings this"}, {Text: "mail me @ home"}}},
		},
		{
			name: "windows newlines and trailing spaces",
			body: "a  \r\nb\r\n",
			want: Doc{Lines: []Line{{Text: "a"}, {Text: "b"}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Parse(tt.body); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Parse()\n got  %#v\n want %#v", got, tt.want)
			}
		})
	}
}
