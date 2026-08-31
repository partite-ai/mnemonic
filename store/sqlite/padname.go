package sqlite

import (
	"database/sql/driver"
	"fmt"
	"sync"

	modernc "modernc.org/sqlite"
	"zombiezen.com/go/sqlite"

	"github.com/partite-ai/mnemonic/internal/resolve"
)

// padNameSQL is the name of the function in SQL. The triggers on entities call
// it, so it has to be reachable from the schema.
const padNameSQL = "pad_name"

// registerPadName makes the function available to the driver that migrations
// run on. That driver holds one registry for the process, so this runs one
// time however many stores open.
var registerPadName = sync.OnceValue(func() error {
	err := modernc.RegisterDeterministicScalarFunction(padNameSQL, 1,
		func(_ *modernc.FunctionContext, args []driver.Value) (driver.Value, error) {
			text, ok := args[0].(string)
			if !ok {
				// A null or a number is not a name to pad, so it passes
				// through as it arrived.
				return args[0], nil
			}
			return resolve.Padded(text), nil
		})
	if err != nil {
		return fmt.Errorf("register %s: %w", padNameSQL, err)
	}
	return nil
})

// addPadName makes the function available to one pool connection.
func addPadName(conn *sqlite.Conn) error {
	return conn.CreateFunction(padNameSQL, &sqlite.FunctionImpl{
		NArgs:         1,
		Deterministic: true,
		AllowIndirect: true,
		Scalar: func(_ sqlite.Context, args []sqlite.Value) (sqlite.Value, error) {
			if args[0].Type() != sqlite.TypeText {
				return args[0], nil
			}
			return sqlite.TextValue(resolve.Padded(args[0].Text())), nil
		},
	})
}
