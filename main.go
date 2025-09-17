package main

import (
	"fmt"
	"io"
	"net/http"
	"os/exec"
)

const (
	KB = 1024
	MB = 1024 * KB
	GB = 1024 * MB
)

func streamTTS(w http.ResponseWriter, r *http.Request) {
	text := `
A rainbow is an optical phenomenon caused by refraction, internal reflection and dispersion of light in water droplets resulting in a continuous spectrum of light appearing in the sky. The rainbow takes the form of a multicoloured circular arc. Rainbows caused by sunlight always appear in the section of sky directly opposite the sun. Rainbows can be caused by many forms of airborne water. These include not only rain, but also mist, spray, and airborne dew.

Rainbows can be full circles. However, the observer normally sees only an arc formed by illuminated droplets above the ground, and centered on a line from the Sun to the observer's eye.

In a primary rainbow, the arc shows red on the outer part and violet on the inner side. This rainbow is caused by light being refracted when entering a droplet of water, then reflected inside on the back of the droplet and refracted again when leaving it.

In a double rainbow, a second arc is seen outside the primary arc, and has the order of its colours reversed, with red on the inner side of the arc. This is caused by the light being reflected twice on the inside of the droplet before leaving it. 
	`

	// Run Piper TTS
	cmdPiper := exec.Command("python", "piper_api.py", "--voice", "en_US-lessac-high")

	// Convert PCM to streaming-friendly Ogg/Opus
	cmdFfmpeg := exec.Command("ffmpeg",
		"-f", "s16le", "-ar", "22050", "-ac", "1", "-i", "pipe:0",
		"-c:a", "libopus", "-b:a", "64k",
		"-f", "ogg", "pipe:1",
	)

	// Connect Piper → FFMPEG
	piperOut, err := cmdPiper.StdoutPipe()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	cmdFfmpeg.Stdin = piperOut

	// Connect FFMPEG → HTTP response
	ffmpegOut, err := cmdFfmpeg.StdoutPipe()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Pipe text into Piper
	piperIn, err := cmdPiper.StdinPipe()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Start both processes
	if err := cmdPiper.Start(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := cmdFfmpeg.Start(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Feed the text asynchronously
	go func() {
		defer piperIn.Close()
		io.WriteString(piperIn, text)
	}()

	// Set streaming headers
	w.Header().Set("Content-Type", "audio/ogg")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Access-Control-Allow-Origin", "*") // allow testing from browser
	w.WriteHeader(http.StatusOK)

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}

	// Stream audio chunks
	buf := make([]byte, 4*KB)
	for {
		n, err := ffmpegOut.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				fmt.Println("Write error:", werr)
				break
			}
			flusher.Flush()
			fmt.Printf("Sent packet: %d bytes\n", n) // log each packet
		}
		if err == io.EOF {
			fmt.Println("Stream finished")
			break
		}
		if err != nil {
			fmt.Println("Stream error:", err)
			break
		}
	}

	// Wait for processes to finish
	cmdFfmpeg.Wait()
	cmdPiper.Wait()
}

func main() {
	http.Handle("/", http.FileServer(http.Dir("./static")))
	http.HandleFunc("/stream", streamTTS)

	fmt.Println("Server starting on :9999")
	if err := http.ListenAndServe(":9999", nil); err != nil {
		fmt.Println("Server failed:", err)
	}
}
