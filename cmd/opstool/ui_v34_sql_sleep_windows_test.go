package main

import "time"

func sleepV34(ms int) { time.Sleep(time.Duration(ms) * time.Millisecond) }
