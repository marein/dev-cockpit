package render

// GlobalTriggersData is the list column of the global triggers, the standing
// ones and apart from them the spent ones, and the page while there is none.
// Path is the page the column stands beside, Older how many spent ones the
// list holds back.
type GlobalTriggersData struct {
	Page
	Path     string
	Standing []GlobalTriggerRow
	Spent    []GlobalTriggerRow
	Older    int
	NewURL   string
	Examples []GlobalTriggerExample
}

// GlobalTriggerExample is one the empty area offers: what it is called, what
// the user gets from it and the form it fills in.
type GlobalTriggerExample struct {
	Name  string
	Gives string
	Icon  string
	URL   string
}

// GlobalTriggerRow is one of them: the trigger, the start of its newest answer
// or, where that one Failed, why, and when it came. Target is what its news
// reports under, News that some is unread, Asks that an approval of it waits,
// Active that its page is the one beside the list.
type GlobalTriggerRow struct {
	Trigger    AssistantTriggerView
	URL        string
	Target     string
	News       bool
	Asks       bool
	Active     bool
	Answer     string
	AnsweredAt string
	Failed     bool
}

// GlobalTriggerData is the page of one global trigger. Entries are the answers
// and notes it renders, the newest first, Kept the ids of all it keeps in that
// order. Approvals are its open questions, each the JSON the dialog gets.
// Reacting is what the reaction that runs right now answers, empty while none
// does.
type GlobalTriggerData struct {
	Page
	Ctx           GlobalTriggersData
	Trigger       AssistantTriggerView
	URL           string
	ListURL       string
	Approvals     []string
	Reacting      string
	ReactingSince string
	Kept          []string
	Entries       []AssistantMessageView
}
