package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

const (
	defaultBotPrefix           = "^"
	defaultBotRootCmd          = "ripbozo"
	twitchHelixBaseUrl         = "https://api.twitch.tv/helix/"
	twitchAuthBaseUrl          = "https://id.twitch.tv/oauth2/"
	twitchDefaultTimeoutLength = 10
)

var (
	twitchClientID     string
	twitchClientSecret string
	twitchRedirectURL  string
	twitchCallbackURL  string
	botCmdPrefix       string
	botCmdRoot         string
	fullCmd            string
	subCmdHandlers     map[string]SubCmd
)

func init() {

	// Set log level
	setDebug := flag.Bool("debug", false, "Set logging to debug")
	flag.Parse()
	if *setDebug == true {
		slog.SetLogLoggerLevel(slog.LevelDebug)
	}

	if err := godotenv.Load(); err != nil {
		log.Fatalln(err)
	}

	twitchClientID = os.Getenv("TWITCH_CLIENT_ID")
	twitchClientSecret = os.Getenv("TWITCH_CLIENT_SECRET")
	twitchRedirectURL = os.Getenv("TWITCH_REDIRECT_URL")
	twitchCallbackURL = os.Getenv("TWITCH_CALLBACK_URL")

	botCmdPrefix = os.Getenv("BOT_CMD_PREFIX")
	botCmdRoot = os.Getenv("BOT_CMD_ROOT")

	if botCmdPrefix == "" {
		botCmdPrefix = defaultBotPrefix
	}

	if botCmdRoot == "" {
		botCmdRoot = defaultBotRootCmd
	}

	fullCmd = botCmdPrefix + botCmdRoot

	slog.Info(fmt.Sprintf("Bot prefix and root cmd: %s%s", botCmdPrefix, botCmdRoot))

	// List the available subCmdHandlers and the function
	subCmdHandlers = map[string]SubCmd{
		"help": {Cmd: "help", Description: fmt.Sprintf("Display all cmds \u2022 Usage: %s help", fullCmd), Run: handleHelp},
		"ping": {
			Cmd:         "ping",
			Description: fmt.Sprintf("Sends a Pong Back \u2022 Usage: %s ping", fullCmd),
			Run:         handlePing,
		},
		"coinflip": {
			Cmd:         "coinflip",
			Description: fmt.Sprintf("Heads or Tails. You can play by yourself or mention someone. \u2022 Usage: %s coinflip [@user]", fullCmd),
			Run:         handleCoinFlip,
		},
	}
}

func main() {

	twitchBot := NewTwitchBot()

	fs := http.FileServer(http.Dir("static"))
	http.Handle("/static/", http.StripPrefix("/static/", fs))

	// Serve the index.html file for the root URL "/"
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, "static/index.html")
	})

	// HealthCheck
	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)

		response := struct {
			Status string
		}{
			Status: "Healthy",
		}

		err := json.NewEncoder(w).Encode(response)
		if err != nil {
			log.Printf("error encoding response struct: %v", err)
		}

	})

	// This is only for the twitchbot account and gettin the UserAccessToken at startup
	http.HandleFunc("/botoauth", func(w http.ResponseWriter, r *http.Request) {
		urlParameters := r.URL.Query()
		for k, v := range urlParameters {
			fmt.Fprintf(w, "Param %s => %v\n", k, v)
			if k == "code" {

				twitchBot.UserAccessToken = getUserAccessToken(v[0], "botoauth")

				if twitchBot.UserAccessToken.Token != "" {
					twitchBot.Configured = true
				} else {
					log.Panicln("Unsuccessful in intializing TwitchBot")
				}
			}

		}
	})

	http.HandleFunc("/oauth", func(w http.ResponseWriter, r *http.Request) {

		if twitchBot.Configured == false {

			error_message := "TwitchBot has not been initalized yet. Cannot complete authentication\n\n"

			log.Print(error_message)
			fmt.Fprint(w, error_message)

		} else {
			urlParameters := r.URL.Query()
			for k, v := range urlParameters {
				fmt.Fprintf(w, "Param %s => %v\n", k, v)
				if k == "code" {

					user, _ := twitchBot.NewUser(v[0])
					fmt.Printf("New User Struct Created: %+v\n\n", *user)

					twitchBot.SubscribeToTwitchChat(user.ID)
				}

			}
		}

	})

	http.HandleFunc("/event", func(w http.ResponseWriter, r *http.Request) {

		twitchMessageID := r.Header.Get("Twitch-Eventsub-Message-Id")
		twitchMessageTimestamp := r.Header.Get("Twitch-Eventsub-Message-Timestamp")
		twitchMessageSignature := r.Header.Get("Twitch-Eventsub-Message-Signature")

		// If headers don't exist. This is not coming from twitch (most likely)
		if twitchMessageID == "" && twitchMessageTimestamp == "" && twitchMessageSignature == "" {

			// TODO: find something better to put here or just return and do nothing else
			// Placeholder code to just test things
			io.WriteString(w, "/event is reachable")
			return
		}

		defer r.Body.Close()
		body, err := io.ReadAll(r.Body)
		if err != nil {
			log.Printf("Error reading body: %v\n", err)
			return
		}

		// Now we verify the signature to make sure this is actually coming from twitch.
		if !twitchBot.VerifyEventSignature(twitchMessageID+twitchMessageTimestamp+string(body), twitchMessageSignature) {
			log.Println("Twitch Verfication Failed")
			return
		}

		if r.Header.Get("Twitch-Eventsub-Message-Type") == "webhook_callback_verification" {

			var reqChallenge struct {
				Challenge string `json:"challenge"`
			}

			if err := json.Unmarshal(body, &reqChallenge); err != nil {
				log.Print("Unable to unmarshall the challenge value")
				return
			} else {

				w.Header().Set("Content-Type", "text/plain")
				w.WriteHeader(http.StatusOK)
				io.WriteString(w, reqChallenge.Challenge)

				// TODO: improve this logic
				// This is ok but I would rather implement a go routine inside the
				// manageActiveChannelChatMessageSubscriptions func that attempts multiple times
				// until the status becomes active. After a certain amount of attempts we can throw an error
				go func() {
					time.Sleep(6 * time.Second)
					twitchBot.manageActiveChannelChatMessageSubscriptions()
					slog.Info("Added a new Subsription", "Twitch Bot Struct", fmt.Sprintf("%+v", *twitchBot))
				}()
				return

			}

		}

		// This is where the main logic is done for each chat message receieved
		var response map[string]any
		if err := json.Unmarshal([]byte(body), &response); err != nil {
			log.Println("Error:", err)
			return
		}

		if eventMessage, ok := response["event"].(map[string]any); ok {

			twitchChannel := eventMessage["broadcaster_user_name"].(string)
			chatterId := eventMessage["chatter_user_id"].(string)
			chatterUserName := eventMessage["chatter_user_name"].(string)
			chatMessage := eventMessage["message"].(map[string]any)["text"].(string)

			slog.Info("CHAT MESSAGE", "twitch_channel", twitchChannel, "id", chatterId, "username", chatterUserName, "message", chatMessage)

			if strings.HasPrefix(chatMessage, fmt.Sprintf("%s%s", botCmdPrefix, botCmdRoot)) {
				chatCmd, err := NewChatCmd(eventMessage)

				if err != nil {
					slog.Error(err.Error())
					if errors.Is(err, SubCmdDoesntExistError) || errors.Is(err, NoSubCmdError) {
						handleHelp(twitchBot, chatCmd)
					}
					return
				}
				chatCmd.Subcmd.Run(twitchBot, chatCmd)
				return

			}
		}

	})

	log.Printf("Listening on \033[32m http://localhost:8080\033[0m\n\n")
	err := http.ListenAndServe(":8080", nil)
	if err != nil {
		log.Fatal(err)
	}

}
