package redisstore

const (
	ChannelAuthRevocations = "spiel:auth:revocations"
	RoomScanPattern        = "spiel:room:????"
	SoloScanPattern        = "spiel:solo:*"
)

func RoomMetaKey(code string) string       { return "spiel:room:" + code }
func RoomPlayersKey(code string) string    { return "spiel:room:" + code + ":players" }
func RoomKicksKey(code string) string      { return "spiel:room:" + code + ":kicks" }
func RoomMatchKey(code string) string      { return "spiel:room:" + code + ":match" }
func RoomEventsChannel(code string) string { return "spiel:room:" + code + ":events" }

func SoloMetaKey(sessionID string) string       { return "spiel:solo:" + sessionID }
func SoloMatchKey(sessionID string) string      { return "spiel:solo:" + sessionID + ":match" }
func SoloEventsChannel(sessionID string) string { return "spiel:solo:" + sessionID + ":events" }
