package platform

// pushSound is RelayPushPayload.sound: "none" when the device's Sound is
// off or the mailbox is silent, the bundled file of a mailbox sound, else
// "default".
func pushSound(deviceSound bool, mailbox string) string {
	if !deviceSound || mailbox == "none" {
		return "none"
	}
	switch mailbox {
	case "chime", "bell", "ping":
		return mailbox + ".wav"
	}
	return "default"
}
