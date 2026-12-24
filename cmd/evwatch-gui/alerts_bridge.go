package main

import "github.com/egoist/mygo"

func mygoNotifSupported() bool { return mygo.NotificationsSupported() }

func newLocalNotification(title, body string) error {
	return mygo.NewNotification(mygo.NotificationOptions{Title: title, Body: body}).Show()
}
