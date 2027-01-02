package main

// In here we implement the logic of each game we have available
// for the chatters

type Game interface {
	Name() string
}

type Match struct {
	isRunning  bool
	Challenger User
	Challenged User
	Winner     *User
	Current    Game
}

type CoinFlip struct {
	Call   string
	Result string
}

func (c *CoinFlip) Name() string {
	return "coinflip"
}
