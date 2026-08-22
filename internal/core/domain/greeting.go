package domain

// Greeting is the domain entity produced by the core.
type Greeting struct {
	Text string
}

func NewGreeting(text string) Greeting {
	return Greeting{Text: text}
}
