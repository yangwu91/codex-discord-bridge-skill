package bridge

import (
	"context"
	"errors"
)

func RunTray(context.Context, string) error {
	return errors.New("use the terminal or logs --follow on Linux")
}
