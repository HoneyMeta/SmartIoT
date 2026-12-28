package core

import (
	"testing"
	"time"
)

func TestLateUplinkCannotReviveConnection(t *testing.T) {
	q := make(chan *Uplink, 1)
	c := &Core{in: []chan *Uplink{q}}
	d := &Device{state: "offline", enabled: true}
	d.product.Store(&Product{})
	// The event timestamp is supplied by the device and is not a reliable clock.
	c.Submit(&Uplink{Dev: d, Kind: UpBeat, At: time.Now().Add(time.Hour)})
	c.Gone(d, "link dropped")
	c.process(<-q)
	if d.State() != "offline" || !d.Seen().IsZero() {
		t.Fatal("old uplink revived a lost connection")
	}
	d.state = "online"
	epoch := d.sessionEpoch.Load()
	d.sessionEpoch.Add(1)
	c.transition(d, "offline", "old connection", epoch)
	if d.State() != "online" {
		t.Fatal("old session took replacement offline")
	}
}
