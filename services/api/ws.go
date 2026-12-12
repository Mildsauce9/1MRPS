package main

import (
	"log"
	"net/http"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool{
		return true;
	},
}

func handleUserWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, error := upgrader.Upgrade(w, r, nil);
	if error != nil{
		log.Printf("websocket connection failed because : %v", error)
		return
	}
	defer conn.Close();
	chatId := r.URL.Query().Get("chatId");
	if chatId == ""{
		log.Printf("chat not found");
		return
	}
	for
	{
		_, message, err := conn.ReadMessage();
		if err != nil{
			log.Printf("error reading message : %v", err)
			return
		}
		log.Printf("message recieved : %s", message);

	}

}
