package platform

// wsUpdating tells connected apps the Hub is about to restart into a new
// version (on), or won't after all (off). Protocol ServerWsMessage
// "hub.updating".
type wsUpdating struct {
	Type     string `json:"type"`
	Version  string `json:"version"`
	Updating bool   `json:"updating"`
}

// AnnounceUpdating sends "hub.updating" to every connected app and sets
// HubInfo.updating, so apps can say the Hub is updating instead of showing
// it as offline while it restarts.
func (p *Platform) AnnounceUpdating(version string, on bool) {
	p.updating.Store(on)
	data := marshalWS(wsUpdating{Type: "hub.updating", Version: version, Updating: on})
	p.ws.each(func(c *wsConn) { c.enqueue(wsOut{data: data}) })
}
