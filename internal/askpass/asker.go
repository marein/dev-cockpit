package askpass

// AskedByTrigger is the AskedBy of an approval a global trigger asks for.
const AskedByTrigger = "trigger"

// Asker is who asks an approval in one line, the name with the short id that
// tells two of the same name apart.
func (q Question) Asker() string {
	if q.AssistantID == "" {
		return q.Assistant
	}
	return q.Assistant + " · " + q.AssistantID
}
