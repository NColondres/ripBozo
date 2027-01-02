package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
)

type TwitchBot struct {
	UserId          string `json:"user_id,omitempty"`
	UserName        string `json:"user_name,omitempty"`
	AppAccessToken  AppAccessToken
	UserAccessToken UserAccessToken
	Configured      bool
	Secret          string
	Subscriptions   channelChatMessageSubscriptions
}

type TwitchUserInfoResponse struct {
	Data []User `json:"data"`
}

type Subscription struct {
	Id        string `json:"id"`
	Status    string `json:"status"`
	Type      string `json:"type"`
	Condition struct {
		BroadcasterUserId string `json:"broadcaster_user_id"`
		UserId            string `json:"user_id"`
	} `json:"condition"`
	Match *Match
}

type channelChatMessageSubscriptions []Subscription

func (bot TwitchBot) printUserAccessTokenURL() {

	scopes := []string{"user:bot", "user:read:chat", "user:write:chat", "moderator:manage:banned_users"}
	queryParams := url.Values{
		"response_type": {"code"},
		"client_id":     {twitchClientID},
		"redirect_uri":  {fmt.Sprintf("%s/botoauth", twitchRedirectURL)},
		"scope":         {strings.Join(scopes, " ")},
	}

	url := twitchAuthBaseUrl + "authorize?" + queryParams.Encode()

	fmt.Printf("\033[32mIMPORTANT!\033[0m. You must use this URL to fully authenticate the Twitch Bot.\nPaste into a browser that is signed into the %s account\n\n\033[32m%s\033[0m\n\n", os.Getenv("TWITCH_USERNAME"), url)

}

// TODO: add logic to see if the bot is already authenticated
// the app access token dissapears after restart of the app.
// We gotta implement a way to store already active tokens between restarts.
func NewTwitchBot() *TwitchBot {

	var bot = new(TwitchBot)

	bot.Secret = "random_string_for_now"

	bot.printUserAccessTokenURL()

	scopes := []string{"user:bot", "user:read:chat", "user:write:chat"}
	queryParams := url.Values{
		"client_id":     {twitchClientID},
		"client_secret": {twitchClientSecret},
		"grant_type":    {"client_credentials"},
		"scope":         {strings.Join(scopes, " ")},
	}

	fullURL := twitchAuthBaseUrl + "token?" + queryParams.Encode()

	resp, err := http.Post(fullURL, "application/json", http.NoBody)
	if err != nil {
		log.Fatalln(err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Fatalln(err)
	}

	json.Unmarshal(body, &bot.AppAccessToken)

	user := bot.getUserInfo(os.Getenv("TWITCH_USERNAME"))

	bot.UserId = user.ID
	bot.UserName = user.DisplayName

	err = bot.manageActiveChannelChatMessageSubscriptions()
	if err != nil {
		slog.Error("Unable to add active subscriptions")
	}

	fmt.Printf("Twitch Bot Info:\n    %+v\n", *bot)
	return bot
}

func (bot *TwitchBot) getUserInfo(login string) User {
	queryParams := url.Values{
		"login": {login},
	}

	client := &http.Client{}

	req, err := http.NewRequest("GET", twitchHelixBaseUrl+"users?"+queryParams.Encode(), http.NoBody)
	if err != nil {
		log.Fatalln(err)
	}

	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", bot.AppAccessToken.Token))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Client-Id", os.Getenv("TWITCH_CLIENT_ID"))

	resp, err := client.Do(req)
	if err != nil {
		log.Fatalln(err)
	}

	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Fatalln(err)
	}

	var userInfoResponse = new(TwitchUserInfoResponse)

	json.Unmarshal(body, userInfoResponse)

	fmt.Printf("Twitch User Info: %+v\n\n", *userInfoResponse)

	return userInfoResponse.Data[0]
}

func (bot TwitchBot) NewUser(authorizationCode string) (*User, error) {

	var err error
	token := getUserAccessToken(authorizationCode, "oauth")
	fmt.Printf("New User Access Token Struct Created: %+v\n\n", token)

	login, err := token.ValidateToken()

	if err != nil {
		log.Println(err)
	}

	user := bot.getUserInfo(login)

	user.UserAccessToken = token

	return &user, err

}

func (bot *TwitchBot) SubscribeToTwitchChat(broadcasterUserID string) error {

	url := twitchHelixBaseUrl + "eventsub/subscriptions"

	payload := map[string]any{
		"type":    "channel.chat.message",
		"version": "1",
		"condition": map[string]string{
			"broadcaster_user_id": broadcasterUserID,
			"user_id":             bot.UserId,
		},
		"transport": map[string]string{
			"method":   "webhook",
			"callback": fmt.Sprintf("%s/event", twitchCallbackURL),
			"secret":   bot.Secret,
		},
	}

	bodyBytes, err := json.Marshal(payload)

	req, err := http.NewRequest("POST", url, bytes.NewReader(bodyBytes))

	req.Header.Set("Authorization", "Bearer "+bot.AppAccessToken.Token)
	req.Header.Set("Client-Id", twitchClientID)
	req.Header.Set("Content-Type", "application/json")

	client := http.Client{}

	resp, err := client.Do(req)
	if err != nil {
		log.Println(err)
	}

	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Println(err)
	}

	fmt.Println(string(body))

	return err
}

func (bot *TwitchBot) manageActiveChannelChatMessageSubscriptions() (err error) {

	req, err := http.NewRequest(http.MethodGet, twitchHelixBaseUrl+"eventsub/subscriptions?status=enabled", nil)
	if err != nil {
		slog.Error(err.Error())
		return err
	}

	req.Header.Add("Authorization", "Bearer "+bot.AppAccessToken.Token)
	req.Header.Add("Client-Id", twitchClientID)

	client := http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		slog.Error(err.Error())
		return err
	}

	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		slog.Error(err.Error())
		return err
	}

	if resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("got a %d response code", resp.StatusCode)
		slog.Error(err.Error())
		return err
	}

	var jsonResponse struct {
		Data []Subscription `json:"data"`
	}

	err = json.Unmarshal(body, &jsonResponse)
	if err != nil {
		slog.Error(err.Error())
		return err
	}

	activeIds := make(map[string]bool)
	for _, sub := range jsonResponse.Data {
		if sub.Type == "channel.chat.message" && sub.Status == "enabled" {
			activeIds[sub.Id] = true

			foundSub := slices.ContainsFunc(bot.Subscriptions, func(s Subscription) bool {
				return sub.Id == s.Id
			})

			if !foundSub {
				sub.Match = &Match{}
				bot.Subscriptions = append(bot.Subscriptions, sub)
			}
		}

	}
	bot.Subscriptions = slices.DeleteFunc(bot.Subscriptions, func(s Subscription) bool {
		return !activeIds[s.Id]
	})

	return err
}

func (bot TwitchBot) VerifyEventSignature(messageToCheck string, signature string) bool {

	h := hmac.New(sha256.New, []byte(bot.Secret))

	h.Write([]byte(messageToCheck))

	localSignature := h.Sum(nil)

	_, signature, _ = strings.Cut(signature, "=")

	receivedSignature, err := hex.DecodeString(signature)

	if err != nil {
		log.Println("Unable to decode received signature")
		return false
	}

	if hmac.Equal(localSignature, receivedSignature) {
		return true
	}

	return false
}

// TODO: Write logic to reply specifically to a user's message
// maybe add a replyToParentMessage that takes a string of the messageId.
// If it is empty we assume we are not going to reply to something.
func (bot TwitchBot) SendChatMessage(messageToSend string, broadcasterId string) bool {

	url := twitchHelixBaseUrl + "chat/messages"

	payload := map[string]string{
		"broadcaster_id": broadcasterId,
		"sender_id":      bot.UserId,
		"message":        messageToSend,
	}

	bodyBytes, err := json.Marshal(payload)

	if err != nil {
		slog.Error(err.Error())
		return false
	}

	req, err := http.NewRequest("POST", url, bytes.NewReader(bodyBytes))

	if err != nil {
		slog.Error(err.Error())
		return false
	}

	req.Header.Set("Authorization", "Bearer "+bot.AppAccessToken.Token)
	req.Header.Set("Client-Id", twitchClientID)
	req.Header.Set("Content-Type", "application/json")

	client := http.Client{}

	resp, err := client.Do(req)
	if err != nil {
		slog.Error(err.Error())
		return false
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		slog.Error(err.Error())
	} else {
		fmt.Printf("Sent Message Reponse: %s\n", string(body))
	}

	return true
}

func (bot TwitchBot) TimeoutChatter(broadcasterId string, chatterId string, reason string, timeoutLength int) bool {

	url, err := url.Parse(twitchHelixBaseUrl + "moderation/bans")
	if err != nil {
		slog.Error(err.Error())
		return false
	}
	q := url.Query()
	q.Set("broadcaster_id", broadcasterId)
	q.Set("moderator_id", bot.UserId)
	url.RawQuery = q.Encode()

	payload := map[string]map[string]any{
		"data": {
			"user_id":  chatterId,
			"reason":   reason,
			"duration": timeoutLength,
		},
	}

	bodyBytes, _ := json.Marshal(payload)

	req, err := http.NewRequest("POST", url.String(), bytes.NewBuffer(bodyBytes))
	if err != nil {
		slog.Error(err.Error())
		return false
	}

	req.Header.Set("Authorization", "Bearer "+bot.AppAccessToken.Token)
	req.Header.Set("Client-Id", twitchClientID)
	req.Header.Set("Content-Type", "application/json")

	client := http.Client{}

	resp, err := client.Do(req)
	if err != nil {
		slog.Error(err.Error())
		return false
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		slog.Error(err.Error())
	} else {
		fmt.Printf("Timeout Response: %s\n", string(body))
	}

	return true
}

// Helper functions
func (bot *TwitchBot) getSubscription(broadcasterId string) (sub *Subscription, found bool) {

	for i, v := range bot.Subscriptions {
		if v.Condition.BroadcasterUserId == broadcasterId {
			sub = &bot.Subscriptions[i]
			found = true
			slog.Debug("found matching subscription", "subscription", &sub)
			break
		}
	}

	return sub, found
}
