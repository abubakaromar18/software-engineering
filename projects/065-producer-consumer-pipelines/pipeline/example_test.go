package pipeline_test

import (
	"context"
	"fmt"
	"strings"

	"github.com/abubakaromar18/software-engineering/projects/065-producer-consumer-pipelines/pipeline"
)

func Example() {
	p := pipeline.New(context.Background())

	words := pipeline.FromSlice(p, "words", strings.Fields("fan out then fan in"))
	upper := pipeline.OrderedMap(p, "upper", words,
		func(_ context.Context, w string) (string, error) { return strings.ToUpper(w), nil },
		pipeline.Workers(4))
	long := pipeline.Filter(p, "len>2", upper, func(w string) bool { return len(w) > 2 })

	out, err := pipeline.Collect(p, long)
	fmt.Println(out, err)
	// Output: [FAN OUT THEN FAN] <nil>
}
