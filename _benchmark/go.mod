module accumulator-example

go 1.27

require (
	github.com/lrweck/accumulator v0.0.0-20230204043344-6f6538ed8d35
	github.com/nar10z/go-accumulator/v2 v2.0.1
	golang.org/x/sync v0.25.0
)

replace github.com/nar10z/go-accumulator/v2 => ../
