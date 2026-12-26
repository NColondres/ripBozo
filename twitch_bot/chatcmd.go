package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
)

// TODO:
// here you will put the struct for the chat message.
// Verify the message is a valid command for the bot
// Use cobra package to start parsing the chat message and run commands
//

// type CmdHandler func(bot *TwitchBot, chatCmd ChatCmd)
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

func NewChatCmd(event map[string]any) (ChatCmd, bool) {
	chatCmd := ChatCmd{}

	slog.Debug(fmt.Sprintf("%s%s cmd message found", botCmdPrefix, botCmdRoot))

	eventJson, _ := json.Marshal(event)

	if err := json.Unmarshal(eventJson, &chatCmd); err != nil {
		slog.Error("Invalid event json")
		return chatCmd, false
	}

	wrapper := new(struct {
		Message   Message `json:"message"`
		MessageId string  `json:"message_id"`
	})

	message := Message{}

	if err := json.Unmarshal(eventJson, wrapper); err != nil {
		slog.Error("Unable to unmarshal message")
		return chatCmd, false

	} else {
		message = wrapper.Message
		message.Id = wrapper.MessageId
	}

	// b, _ := json.MarshalIndent(message, "", "    ")
	// fmt.Println("Json:", string(b))
	slog.Debug("Message", "struct", fmt.Sprintf("%+v", message))

	if message.Text != "" {
		splitString := strings.Fields(message.Text)

		if len(splitString) < 2 {
			slog.Error("No sub command provided")
			return chatCmd, false

		} else {

			if s, exist := subCmdHandlers[splitString[1]]; exist {
				chatCmd.Subcmd = s
				chatCmd.Subcmd.Args = splitString[2:]
			} else {
				slog.Error(fmt.Sprintf("Sub command \"%s\" does not exist", splitString[1]))
				return chatCmd, false
			}

		}

	}

	slog.Debug("ChatCmd", "struct", fmt.Sprintf("%+v", chatCmd))

	return chatCmd, true
}

// List the available subCmdHandlers and the function
var subCmdHandlers = map[string]SubCmd{
	"ping": {
		Cmd:         "ping",
		Description: "Sends a Pong to the mentioned user or back to the sending chatter if no person metioned as an argument",
		Run:         handlePing,
	},
}

// Start HANDLERS
func handlePing(bot *TwitchBot, chatCmd ChatCmd) {
	slog.Debug("PONG")

	bot.SendChatMessage("PONG", chatCmd.BroadcasterUserId)
}

// End HANDLERS
