package main

import (
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/maruel/natural"

	"github.com/andreykaipov/goobs"
	goobs_typedefs "github.com/andreykaipov/goobs/api/typedefs"

	//goobs_inputs "github.com/andreykaipov/goobs/api/requests/inputs"
	goobs_scenes "github.com/andreykaipov/goobs/api/requests/scenes"
	goobs_sources "github.com/andreykaipov/goobs/api/requests/sources"
	goobs_ui "github.com/andreykaipov/goobs/api/requests/ui"
)

var client *goobs.Client

const itemrowf = `					<tr><td>%s</td><td>%v</td></tr>
`
const itemf = `		<div class="container text-center border m-6 p-2 w-25 h-25">
			<img src="%s" class="img-fluid border">
			<div><h3>%%s</h3></div>
			<table class="table">
				<thead>
					<tr>
						<th scope="col">name</th>
						<th scope="col">value</th>
					</tr>
				</thead>
				<tbody>
%s
				</tbody>
			</table>
		</div>
`

const addbtnf = `		<div class="container text-center border m-6 p-2 w-25 h-10">
			<button type="submit" form="form" name="add" value="%s" class="btn w-100 h-100"><h1>+</h1></button>
		</div>
`

const pagef = `<!DOCTYPE html>
<html>
<head>
	<!--<meta http-equiv="refresh" content="3">-->
	<link href="https://cdn.jsdelivr.net/npm/bootstrap@6.0.0-alpha.1/dist/css/bootstrap.min.css" rel="stylesheet" integrity="sha384-B/GM4XqrwHnWXNOWMbloTmrYXZg10cakYGmpfsR/bbzQ6JAJI4ihuyADKLnBgrCe" crossorigin="anonymous">
	<style>
		.h-10 {
			height: 10rem;
		}
	</style>
	<title>Director</title>
</head>
<body class="m-5">
	<div class="d-flex flex-wrap justify-content-center">
%s
	</div>
	<form id="form" method="post" action=""></form>
</body>
</html>`

const speakerscenef = "Speaker %d"
const speakerscenere = "^Speaker ([0-9]+)$"

var page atomic.Value
var mu sync.Mutex

type speaker struct {
	scene string
	itemf string
	item  string
}

var speakers []speaker

//NOTE: MT unsafe
func makescreenshot(uuid string) (string, error) {
	params := goobs_sources.NewGetSourceScreenshotParams().WithSourceUuid(uuid).WithImageCompressionQuality(-1).WithImageFormat("png")
	screenshot, err := client.Sources.GetSourceScreenshot(params)
	if err != nil {
		return "", err
	}
	return screenshot.ImageData, nil
}

var chars = []rune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789")

func randompasswd(n int) string {
	b := make([]rune, n)
	for i := range b {
		b[i] = chars[rand.Intn(len(chars))]
	}
	return string(b)
}

func render() {
	var items strings.Builder
	mu.Lock()
	for _, v := range speakers {
		items.WriteString(v.item)
	}
	mu.Unlock()
	items.WriteString(fmt.Sprintf(addbtnf, "last"))
	page.Store(fmt.Sprintf(pagef, items.String()))
	/*
		for {
			mu.Lock()
			list, err := client.Inputs.GetInputList()
			mu.Unlock()
			if err != nil {
				log.Fatal(err)
			}
			var items strings.Builder
			for _, v := range list.Inputs {
				params := goobs_inputs.NewGetInputSettingsParams().WithInputUuid(v.InputUuid)
				mu.Lock()
				settings, err := client.Inputs.GetInputSettings(params)
				mu.Unlock()
				if err != nil {
					log.Fatal(err)
				}
				var rows strings.Builder
				for l, w := range settings.InputSettings {
					rows.WriteString(fmt.Sprintf(itemrowf, l, w))
				}
				screenshot, _ := makescreenshot(v.InputUuid)
				items.WriteString(fmt.Sprintf(itemf, screenshot, v.InputName, rows.String()))
			}

			page.Store(fmt.Sprintf(pagef, items.String()))
			time.Sleep(5 * time.Second)
		}
	*/
}

func getscreenshots() {
	for {
		mu.Lock()
		for _, v := range speakers {
			screenshot, _ := makescreenshot(v.scene)
			v.item = fmt.Sprintf(v.itemf, screenshot)
		}
		mu.Unlock()
		render()
		time.Sleep(5 * time.Second)
	}
}

func add(index int) {
	i := index

	mu.Lock()

	if i == -1 {
		i = len(speakers)
	} else if i < 0 || i >= len(speakers) {
		mu.Unlock()
		return
	}

	params := goobs_scenes.NewCreateSceneParams().WithSceneName(fmt.Sprintf(speakerscenef, i))
	//newscene, err := client.Scenes.CreateScene(params)
	_, err := client.Scenes.CreateScene(params)
	if err != nil {
		log.Fatal(err)
	}

	mu.Unlock()
	render()
}

func handler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		err := r.ParseForm()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		for k, _ := range r.PostForm {
			val := r.PostForm.Get(k)
			switch k {
			case "transit":
				if r.PostForm.Get(k) == "transit" {
					mu.Lock()
					_, err := client.Transitions.TriggerStudioModeTransition()
					mu.Unlock()
					if err != nil {
						http.Error(w, err.Error(), http.StatusInternalServerError)
						return
					}
				}
			case "studiomode":
				params := goobs_ui.NewSetStudioModeEnabledParams().WithStudioModeEnabled(r.PostForm.Get(k) == "enable")
				mu.Lock()
				_, err := client.Ui.SetStudioModeEnabled(params)
				mu.Unlock()
				if err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
			case "add":
				if val == "last" {
					add(-1)
				}
			}

			log.Print(k)
		}
	}

	_, err := fmt.Fprint(w, page.Load().(string))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}

func comparescenes(a, b *goobs_typedefs.Scene) int {
	return natural.Compare(a.SceneName, b.SceneName)
}

func main() {
	var err error
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "%s [password]\n", os.Args[0])
		os.Exit(1)
	}

	rand.Seed(time.Now().UnixNano())

	log.Printf("password: %s", os.Args[1])

	client, err = goobs.New("localhost:4455", goobs.WithPassword(os.Args[1]))
	if err != nil {
		log.Fatal(err)
	}
	defer client.Disconnect()

	version, err := client.General.GetVersion()
	if err != nil {
		log.Fatal(err)
	}

	log.Print("OBS Studio version: ", version.ObsVersion)
	log.Print("Server protocol version: ", version.ObsWebSocketVersion)
	log.Print("Client protocol version: ", goobs.ProtocolVersion)
	log.Print("Client library version: ", goobs.LibraryVersion)

	list, _ := client.Scenes.GetSceneList()
	slices.SortFunc(list.Scenes, comparescenes)
	re := regexp.MustCompile(speakerscenere)
	i := 0
	for _, v := range list.Scenes {
		match := re.FindStringSubmatch(v.SceneName)
		if match == nil {
			continue
		}
		log.Print("Loading scene: ", v.SceneName)
		index, err := strconv.Atoi(match[1])
		if err != nil { //how?
			log.Fatal(err)
		}
		for ; i != index; i++ {
			speakers = append(speakers, speaker{})
		}

		speakers = append(speakers, speaker{scene: v.SceneUuid})
		i++
	}

	for _, v := range speakers {
		fmt.Println(v.scene)
	}

	page.Store("")
	go getscreenshots()

	http.HandleFunc("/director", handler)
	log.Print("Starting listening...")
	log.Fatal(http.ListenAndServe("localhost:31337", nil))
}
