package main

import (
	"fmt"
	"io"
	"net/http"
	"os/exec"

	"github.com/labstack/echo/v4"
)

const (
	KB = 1024
	MB = 1024 * KB
	GB = 1024 * MB
)

func streamTTS(c echo.Context) error {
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
		return c.String(http.StatusInternalServerError, err.Error())
	}
	cmdFfmpeg.Stdin = piperOut

	// Connect FFMPEG → HTTP response
	ffmpegOut, err := cmdFfmpeg.StdoutPipe()
	if err != nil {
		return c.String(http.StatusInternalServerError, err.Error())
	}

	// Pipe text into Piper
	piperIn, err := cmdPiper.StdinPipe()
	if err != nil {
		return c.String(http.StatusInternalServerError, err.Error())
	}

	// Start both processes
	if err := cmdPiper.Start(); err != nil {
		return c.String(http.StatusInternalServerError, err.Error())
	}
	if err := cmdFfmpeg.Start(); err != nil {
		return c.String(http.StatusInternalServerError, err.Error())
	}

	// Feed the text asynchronously
	go func() {
		defer piperIn.Close()
		io.WriteString(piperIn, text)
	}()

	// Set streaming headers
	c.Response().Header().Set(echo.HeaderContentType, "audio/ogg")
	c.Response().Header().Set("Cache-Control", "no-cache")
	c.Response().Header().Set("Access-Control-Allow-Origin", "*")
	c.Response().WriteHeader(http.StatusOK)

	flusher, ok := c.Response().Writer.(http.Flusher)
	if !ok {
		return c.String(http.StatusInternalServerError, "Streaming unsupported")
	}

	// Stream audio chunks
	buf := make([]byte, 4*KB)
	for {
		n, err := ffmpegOut.Read(buf)
		if n > 0 {
			if _, werr := c.Response().Write(buf[:n]); werr != nil {
				fmt.Println("Write error:", werr)
				break
			}
			flusher.Flush()
			fmt.Printf("Sent packet: %d bytes\n", n)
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

	// Wait for processes
	cmdFfmpeg.Wait()
	cmdPiper.Wait()

	return nil
}

func main() {
	e := echo.New()

	// Static files
	e.Static("/", "static")

	// Streaming route
	e.GET("/stream", streamTTS)

	fmt.Println("Server starting on :9999")
	if err := e.Start(":9999"); err != nil {
		fmt.Println("Server failed:", err)
	}
}
