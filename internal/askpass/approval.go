package askpass

// PutApproval puts the approval question up and answers the wait for its
// decision. Questions put up one after the other stand in that order, whoever
// waits first. decided is false where the action ended before anybody decided,
// which is what a timeout looks like; a denial is a decision, with Approved
// false.
func (a *Action) PutApproval() (wait func() (decision Decision, decided bool)) {
	if a.approval == nil {
		return func() (Decision, bool) { return Decision{}, false }
	}
	answered := a.park(*a.approval)
	return func() (Decision, bool) {
		got, ok := answered()
		return got.decision, ok && !got.ended
	}
}

// AskApproval puts the approval question up and waits for its decision, see
// PutApproval.
func (a *Action) AskApproval() (decision Decision, decided bool) {
	return a.PutApproval()()
}
