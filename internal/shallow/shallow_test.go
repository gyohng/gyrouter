package shallow

import "testing"

func TestEdit(t *testing.T) {
	tests := []struct {
		name string
		in   string
		edit func(*Object)
		want string
	}{
		{"untouched values keep their bytes",
			`{ "model": "a", "messages": [ {"role":"user",  "content":"hi <b>"} ], "n": 1.0 }`,
			func(o *Object) { o.SetValue("model", "glm-5.4") },
			`{"model":"glm-5.4","messages":[ {"role":"user",  "content":"hi <b>"} ],"n":1.0}`},
		{"a new key goes last",
			`{"model":"a"}`,
			func(o *Object) { o.SetValue("stream", true) },
			`{"model":"a","stream":true}`},
		{"delete",
			`{"model":"a","temperature":0.2,"top_p":1}`,
			func(o *Object) { o.Delete("temperature") },
			`{"model":"a","top_p":1}`},
		{"rename keeps the place",
			`{"model":"a","max_tokens":100,"stream":true}`,
			func(o *Object) { o.Rename("max_tokens", "max_completion_tokens") },
			`{"model":"a","max_completion_tokens":100,"stream":true}`},
		{"merge is deep, replaces, and null deletes",
			`{"model":"a","thinking":{"type":"enabled"},"user":"u","seed":1}`,
			func(o *Object) {
				_ = o.Merge([]byte(`{"thinking":{"clear_thinking":false},"user":null,"seed":2,"x":[1]}`))
			},
			`{"model":"a","thinking":{"type":"enabled","clear_thinking":false},"seed":2,"x":[1]}`},
		{"a repeated key keeps its last value",
			`{"model":"a","model":"b"}`,
			func(o *Object) {},
			`{"model":"b"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o, err := Parse([]byte(tt.in))
			if err != nil {
				t.Fatal(err)
			}

			tt.edit(o)

			if got := string(o.Bytes()); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestRead(t *testing.T) {
	o, err := Parse([]byte(`{"model":"glm/glm-5.4","stream":true,"n":2}`))
	if err != nil {
		t.Fatal(err)
	}

	if o.Text("model") != "glm/glm-5.4" || o.Text("n") != "" || o.Text("gone") != "" {
		t.Error("Text misread a value")
	}

	if !o.True("stream") || o.True("n") || o.True("gone") {
		t.Error("True misread a value")
	}

	for _, bad := range []string{``, `[1]`, `"x"`, `{"a":`, `{"a":1`} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("Parse accepted %q", bad)
		}
	}
}
