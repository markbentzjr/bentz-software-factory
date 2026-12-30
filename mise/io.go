package mise

import (
	"github.com/markbentzjr/noodle/internal/jsonx"
)

func writeBriefAtomic(path string, brief Brief) error {
	return jsonx.WriteJSONIndented(path, brief)
}
