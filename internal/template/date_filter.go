package template

import (
	"fmt"
	"strings"
	"time"

	"github.com/Notifuse/liquidgo/v5/liquid"
	"github.com/zeroedin/alloy/internal/sitetime"
)

// siteDateFilter is Liquid's date filter with the site's time zone (issue
// #1553). It is liquidgo's own filter, given the date in the site's zone:
// a string without an offset is read in the zone, "now" is now in the
// zone, and every other date is shown in it. Without a zone the input is
// passed on as it is, so the filter is liquidgo's unchanged.
//
// It takes the same arguments as liquidgo's, with the same errors.
func siteDateFilter(_ *liquid.Context, input interface{}, args ...interface{}) (interface{}, error) {
	if len(args) != 1 {
		return nil, liquid.NewArgumentError(fmt.Sprintf("wrong number of arguments (given %d, expected 2)", len(args)+1))
	}
	sf := &liquid.StandardFilters{}
	// An empty format gives the input back as it is, as liquidgo's does.
	if liquid.ToS(args[0], nil) == "" {
		return input, nil
	}
	return sf.Date(dateInSiteZone(input), args[0]), nil
}

// offsetlessDateLayouts are the formats in liquidgo's toDateLayouts that
// carry no zone. liquidgo reads them as UTC; with a site zone they're read
// in it instead. Keep in step with liquidgo's list.
var offsetlessDateLayouts = []string{
	"2006-01-02T15:04:05",
	"2006-01-02T15:04",
	"2006-01-02 15:04:05",
	"2006-01-02 15:04",
	"2006-01-02",
	"2006/01/02 15:04:05",
	"2006/01/02",
	time.ANSIC,
	"January 2, 2006 15:04",
	"January 2, 2006",
	"Jan 2, 2006",
	"2 January 2006 15:04",
	"2 January 2006",
	"2 Jan 2006",
}

// dateInSiteZone returns input as a date in the site's zone, or input as
// it is when there's no zone or it isn't a date. "now" is the time the site
// is shown at (issue #1554).
func dateInSiteZone(input interface{}) interface{} {
	if s, ok := input.(string); ok && sitetime.NowSet() {
		// The words liquid.ToDate reads as the current time.
		if s = strings.ToLower(strings.TrimSpace(s)); s == "now" || s == "today" {
			return sitetime.Now().In(sitetime.Location())
		}
	}
	if !sitetime.Zoned() {
		return input
	}
	if s, ok := input.(string); ok {
		trimmed := strings.TrimSpace(s)
		for _, layout := range offsetlessDateLayouts {
			if t, err := time.ParseInLocation(layout, trimmed, sitetime.Location()); err == nil {
				return t
			}
		}
	}
	d := liquid.ToDate(input)
	if d == nil {
		return input
	}
	return sitetime.In(*d)
}
