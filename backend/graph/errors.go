package graph

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log/slog"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"modernc.org/sqlite"
)

const internalError = "Something went wrong on the server. Try again, and look at the server log if it keeps happening."

// PresentError keeps errors of the database and of files out of the answer:
// their text shows tables, values and paths. The log has them. Every other error
// was written for the reader, and is sent as it is.
func PresentError(ctx context.Context, err error) *gqlerror.Error {
	shown := graphql.DefaultErrorPresenter(ctx, err)
	if !isInternal(err) {
		return shown
	}
	if ctx.Err() == nil { // not just a visitor who left
		slog.Error("a request failed", "path", shown.Path.String(), "error", err.Error())
	}
	shown.Message = internalError
	shown.Extensions = map[string]any{"code": "INTERNAL"}
	return shown
}

func isInternal(err error) bool {
	var database *sqlite.Error
	var file *fs.PathError
	return errors.As(err, &database) || errors.As(err, &file) || errors.Is(err, sql.ErrNoRows) ||
		errors.Is(err, sql.ErrConnDone) || errors.Is(err, sql.ErrTxDone)
}
