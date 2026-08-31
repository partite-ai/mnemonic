package anthropic

import (
	"net/http"
	neturl "net/url"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/partite-ai/mnemonic/provider"
)

// apiError is what the SDK reports for a status, with the headers that came
// with it.
func apiError(status int, header http.Header) error {
	return &anthropic.Error{
		StatusCode: status,
		Request:    &http.Request{Method: "POST", URL: &neturl.URL{}},
		Response:   &http.Response{StatusCode: status, Header: header},
	}
}

func TestABusyServiceIsARateLimit(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		header http.Header
		want   time.Duration
	}{
		{"over the limit, in milliseconds", http.StatusTooManyRequests,
			http.Header{"Retry-After-Ms": {"1500"}}, 1500 * time.Millisecond},
		{"over the limit, in seconds", http.StatusTooManyRequests,
			http.Header{"Retry-After": {"30"}}, 30 * time.Second},
		{"over the limit, with no time", http.StatusTooManyRequests, http.Header{}, 0},
		{"overloaded", statusOverloaded, http.Header{"Retry-After": {"5"}}, 5 * time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			after, limited := provider.Limited(translate(apiError(test.status, test.header)))
			if !limited {
				t.Fatalf("translate() gave no rate limit for %d", test.status)
			}
			if after != test.want {
				t.Errorf("the wait is %s, want %s", after, test.want)
			}
		})
	}
}

func TestAFaultThatIsNotALimitIsLeftAsItIs(t *testing.T) {
	err := apiError(http.StatusInternalServerError, http.Header{})
	got := translate(err)
	if _, limited := provider.Limited(got); limited {
		t.Errorf("translate() made a rate limit of a fault of the service")
	}
	if provider.Refused(got) {
		t.Errorf("translate() made a refusal of a fault of the service")
	}
	if got != err {
		t.Errorf("translate() = %v, want the error as it arrived", got)
	}
}

func TestTheContentThatTheServiceWillNotTakeIsARefusal(t *testing.T) {
	if !provider.Refused(translate(apiError(http.StatusBadRequest, http.Header{}))) {
		t.Errorf("translate() gave no refusal for a request the service would not read")
	}
}

// A Retry-After that names a moment is the time from now until that moment.
func TestAWaitThatNamesAMomentIsTheTimeUntilIt(t *testing.T) {
	at := time.Now().Add(20 * time.Second).UTC()
	header := http.Header{"Retry-After": {at.Format(http.TimeFormat)}}
	after, limited := provider.Limited(translate(apiError(http.StatusTooManyRequests, header)))
	if !limited {
		t.Fatal("translate() gave no rate limit")
	}
	if after < 15*time.Second || after > 21*time.Second {
		t.Errorf("the wait is %s, want about 20s", after)
	}
}
