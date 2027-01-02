package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
)

var (
	NoSubCmdError          = errors.New("No sub cmd provided")
	SubCmdDoesntExistError = errors.New("sub cmd does not exist")
)

type CmdHandler func(bot *TwitchBot, chatCmd ChatCmd)

type SubCmd struct {
	Cmd         string
	Description string
	isMod       bool
	Run         CmdHandler
	Args        []string
}

type ChatCmd struct {
	BroadcasterUserId   string `json:"broadcaster_user_id"`
	BroadcasterUserName string `json:"broadcaster_user_name"`
	ChatterUserId       string `json:"chatter_user_id"`
	ChatterUserName     string `json:"chatter_user_name"`
	MessageId           string `json:"message_id"`
	Subcmd              SubCmd `json:"sub_command"`
}

type Message struct {
	Id        string `json:"message_id"`
	Text      string `json:"text"`
	Fragments []struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Mention *struct {
			UserId   string `json:"user_id"`
			UserName string `json:"user_name"`
		} `json:"mention"`
	} `json:"fragments"`
}

func NewChatCmd(event map[string]any) (ChatCmd, error) {
	chatCmd := ChatCmd{}

	slog.Debug(fmt.Sprintf("%s%s cmd message found", botCmdPrefix, botCmdRoot))

	eventJson, _ := json.Marshal(event)

	if err := json.Unmarshal(eventJson, &chatCmd); err != nil {
		return chatCmd, err
	}

	wrapper := new(struct {
		Message   Message `json:"message"`
		MessageId string  `json:"message_id"`
	})

	message := Message{}

	if err := json.Unmarshal(eventJson, wrapper); err != nil {
		return chatCmd, err

	} else {
		message = wrapper.Message
		message.Id = wrapper.MessageId
	}

	slog.Debug("Message", "struct", fmt.Sprintf("%+v", message))

	// TODO: make chatCmd case insensitive
	if message.Text != "" {
		splitString := strings.Fields(message.Text)

		if len(splitString) < 2 {
			return chatCmd, NoSubCmdError

		} else {
			if s, exist := subCmdHandlers[splitString[1]]; exist {
				chatCmd.Subcmd = s
				chatCmd.Subcmd.Args = splitString[2:]
			} else {
				err := fmt.Errorf("\"%s\" not found: %w", splitString[1], SubCmdDoesntExistError)
				return chatCmd, err
			}

		}

	}

	slog.Debug("ChatCmd", "struct", fmt.Sprintf("%+v", chatCmd))
	return chatCmd, nil
}

// Start HANDLERS
func handlePing(bot *TwitchBot, chatCmd ChatCmd) {
	bot.SendChatMessage("PONG", chatCmd.BroadcasterUserId)
}

func handleHelp(bot *TwitchBot, chatCmd ChatCmd) {
	cmds := slices.Collect(maps.Keys(subCmdHandlers))
	var messageToSend string

	if len(chatCmd.Subcmd.Args) == 0 {
		messageToSend = fmt.Sprint("Cmds: ", strings.Join(cmds, " \u2022 "))

	} else if len(chatCmd.Subcmd.Args) > 1 {
		errMsg := "Too many arguments passed"
		slog.Error(errMsg)
		messageToSend = errMsg

	} else if len(chatCmd.Subcmd.Args) == 1 {

		if handler, exist := subCmdHandlers[chatCmd.Subcmd.Args[0]]; exist {
			messageToSend = handler.Description
		} else {
			messageToSend = fmt.Sprintf("%s is not a valid argument \u2022 Type \"%s help\" for a list of available cmds", chatCmd.Subcmd.Args[0], fullCmd)

		}

	} else {
		slog.Error("Idk how you managed to trigger this. Good job, something is wrong with the logic")
	}

	bot.SendChatMessage(messageToSend, chatCmd.BroadcasterUserId)
}

func handleCoinFlip(bot *TwitchBot, chatCmd ChatCmd) {
	allowedArgs := []string{"heads", "tails"}

	// TODO:
	// We'll keep this simple for now. Its going to be a solo game where you just pass:
	// !rootCmd coinflip heads
	// The 3rd arg will be what the chatter is calling
	// Later we'll add challenging another person

	if len(chatCmd.Subcmd.Args) < 1 || len(chatCmd.Subcmd.Args) > 1 || !slices.Contains(allowedArgs, chatCmd.Subcmd.Args[0]) {
		bot.SendChatMessage(fmt.Sprintf("Invalid args provided \u2022 %s %s {heads|tails}",
			fullCmd, chatCmd.Subcmd.Cmd),
			chatCmd.BroadcasterUserId,
		)
		return
	}

	coinFlip := CoinFlip{
		Call: chatCmd.Subcmd.Args[0],
	}

	// 0 is heads
	// 1 is tails
	coinFlipResult := rand.IntN(2)

	if coinFlipResult == 0 {
		coinFlip.Result = "heads"
	} else {
		coinFlip.Result = "tails"
	}

	if coinFlip.Call != coinFlip.Result {
		bot.SendChatMessage(fmt.Sprintf("You guessed wrong, it was %s", coinFlip.Result), chatCmd.BroadcasterUserId)
		bot.TimeoutChatter(chatCmd.BroadcasterUserId, chatCmd.ChatterUserId, "Losing the coinflip", twitchDefaultTimeoutLength)
	} else {

		bot.SendChatMessage("You guessed correct", chatCmd.BroadcasterUserId)
	}

	_, found := bot.getSubscription(chatCmd.BroadcasterUserId)

	if !found {
		slog.Error("No subscription found for this chat cmd")
	}

	fmt.Println(coinFlipResult)

}

// End HANDLERS
