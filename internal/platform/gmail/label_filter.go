package gmail

import (
	"slices"
	"strings"

	"github.com/go-aie/teamx/internal/platform/notification"
)

const MaxFilterLabels = 100

// LabelFilter applies to each message's own labels, within the fixed INBOX scope.
type LabelFilter struct {
	IncludeAny []string `json:"include_any"`
	ExcludeAny []string `json:"exclude_any"`
}

func (f LabelFilter) Empty() bool { return len(f.IncludeAny) == 0 && len(f.ExcludeAny) == 0 }

func NormalizeLabelFilter(f LabelFilter) (LabelFilter, error) {
	normalize := func(ids []string) ([]string, error) {
		if len(ids) > MaxFilterLabels {
			return nil, notification.ErrRequest
		}
		out := append([]string{}, ids...)
		for _, id := range out {
			if !labelText(id, 256) || strings.TrimSpace(id) != id {
				return nil, notification.ErrRequest
			}
			switch id {
			case "CATEGORY_PERSONAL", "CATEGORY_PROMOTIONS", "CATEGORY_SOCIAL", "CATEGORY_UPDATES", "CATEGORY_FORUMS", "IMPORTANT", "STARRED", "UNREAD":
			case "INBOX", "SPAM", "TRASH", "DRAFT", "DRAFTS", "SENT", "CHAT", "ALL", "ALL_MAIL", "CATEGORY_PURCHASES", "CATEGORY_RESERVATIONS":
				return nil, notification.ErrRequest
			default:
				// Custom IDs are opaque; do not derive an ID from a name or
				// assume that it has a Label_<number> spelling.
			}
		}
		slices.Sort(out)
		return slices.Compact(out), nil
	}
	include, err := normalize(f.IncludeAny)
	if err != nil {
		return LabelFilter{}, err
	}
	exclude, err := normalize(f.ExcludeAny)
	if err != nil {
		return LabelFilter{}, err
	}
	for _, id := range include {
		if slices.Contains(exclude, id) {
			return LabelFilter{}, notification.ErrRequest
		}
	}
	return LabelFilter{IncludeAny: include, ExcludeAny: exclude}, nil
}

func MatchLabelFilter(f LabelFilter, labels []string) bool {
	for _, id := range f.ExcludeAny {
		if slices.Contains(labels, id) {
			return false
		}
	}
	if len(f.IncludeAny) == 0 {
		return true
	}
	for _, id := range f.IncludeAny {
		if slices.Contains(labels, id) {
			return true
		}
	}
	return false
}

func EqualConfig(a, b Config) bool {
	return a.Version == b.Version && a.PlatformID == b.PlatformID && a.Target == b.Target && a.Enabled == b.Enabled && a.Label == b.Label && a.IntervalSeconds == b.IntervalSeconds && a.BackfillSeconds == b.BackfillSeconds && a.BackfillStart.Equal(b.BackfillStart) && slices.Equal(a.LabelFilter.IncludeAny, b.LabelFilter.IncludeAny) && slices.Equal(a.LabelFilter.ExcludeAny, b.LabelFilter.ExcludeAny)
}
