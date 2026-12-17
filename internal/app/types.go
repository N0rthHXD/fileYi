package app

import "time"

const Version = "1.1.0"

const (
	maxHistory  = 100
	maxMessages = 100
)

type InboundRecord struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	RelPath    string    `json:"relPath"`
	SavedPath  string    `json:"savedPath,omitempty"`
	Size       int64     `json:"size"`
	Sender     string    `json:"sender"`
	SenderID   string    `json:"senderId,omitempty"`
	ReceivedAt time.Time `json:"receivedAt"`
}

type TextRecord struct {
	ID         string    `json:"id"`
	Text       string    `json:"text"`
	Sender     string    `json:"sender"`
	SenderID   string    `json:"senderId,omitempty"`
	ReceivedAt time.Time `json:"receivedAt"`
}

type ActiveIncoming struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	RelPath   string    `json:"relPath"`
	Size      int64     `json:"size"`
	Received  int64     `json:"received"`
	Sender    string    `json:"sender"`
	SenderID  string    `json:"senderId,omitempty"`
	StartedAt time.Time `json:"startedAt"`
	Speed     float64   `json:"speed"`
}

type PeerView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	OS      string `json:"os"`
	Version string `json:"version"`
	IP      string `json:"ip"`
	Port    int    `json:"port"`
	Address string `json:"address"`
	Manual  bool   `json:"manual"`
}

type SelfView struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	OS               string   `json:"os"`
	Version          string   `json:"version"`
	Port             int      `json:"port"`
	Addresses        []string `json:"addresses"`
	URLs             []string `json:"urls"`
	Inbox            string   `json:"inbox"`
	InboxDisplay     string   `json:"inboxDisplay"`
	DiscoveryPort    int      `json:"discoveryPort"`
	DiscoveryEnabled bool     `json:"discoveryEnabled"`
}

type State struct {
	Self           SelfView         `json:"self"`
	Peers          []PeerView       `json:"peers"`
	ActiveIncoming []ActiveIncoming `json:"activeIncoming"`
	Inbox          []InboundRecord  `json:"inbox"`
	Messages       []TextRecord     `json:"messages"`
	ManualPeers    []string         `json:"manualPeers"`
	ServerTime     time.Time        `json:"serverTime"`
}

type PersistedData struct {
	Version     int             `json:"version"`
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Inbox       string          `json:"inbox"`
	ManualPeers []string        `json:"manualPeers,omitempty"`
	History     []InboundRecord `json:"history,omitempty"`
	Messages    []TextRecord    `json:"messages,omitempty"`
}

type InfoResponse struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	OS       string `json:"os"`
	Version  string `json:"version"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
}
