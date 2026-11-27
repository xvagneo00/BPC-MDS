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

	goobs_inputs "github.com/andreykaipov/goobs/api/requests/inputs"
	goobs_sceneitems "github.com/andreykaipov/goobs/api/requests/sceneitems"
	goobs_scenes "github.com/andreykaipov/goobs/api/requests/scenes"
	goobs_sources "github.com/andreykaipov/goobs/api/requests/sources"
)

const itemf = `		<div class="container text-center border %%%%s m-6 p-2 w-25">
			<button type="submit" form="form" name="change" value="%d" class="nobtn">
				<img src="%%s" class="img-fluid border">
			</button>
			<div class="m-3"><h3>%s</h3></div>
			<div class="m-3"><input type="text" class="w-75 stoprefresh" onfocus="this.select()" value="%s" readonly></div>
			<div class="m-3"><button type="submit" form="form" name="remove" value="%d" class="btn">Remove</button></div>
		</div>
`

const addbtnf = `		<div class="container text-center border m-6 p-2 w-25 min-h-15">
			<button type="submit" form="form" name="add" value="%v" class="btn w-100 h-100"><h1>+</h1></button>
		</div>
`

const pagef = `<!DOCTYPE html>
<html>
<head>
	<!--<meta http-equiv="refresh" content="3">-->
	<link href="https://cdn.jsdelivr.net/npm/bootstrap@6.0.0-alpha.1/dist/css/bootstrap.min.css" rel="stylesheet" integrity="sha384-B/GM4XqrwHnWXNOWMbloTmrYXZg10cakYGmpfsR/bbzQ6JAJI4ihuyADKLnBgrCe" crossorigin="anonymous">
	<style>
		.min-h-15 {
			min-height: 15rem;
		}
		.nobtn {
			background: none;
			border: none;
			padding: 0;
			cursor: pointer;
		}
	</style>
	<script type="text/javascript">
		var shouldrefresh = true;

		document.addEventListener("DOMContentLoaded", function(event) {
			Array.from(document.getElementsByClassName("stoprefresh")).forEach(function(el) {
				const origonfocus = el.onfocus;
				const origonblur = el.onblur;
				el.onfocus = function() {
					if (origonfocus != null) {
						origonfocus.call(this);
					}
					shouldrefresh = false;
				};
				el.onblur = function() {
					if (origonblur != null) {
						origonblur.call(this);
					}
					shouldrefresh = true;
				};
			});
			setInterval(function() {
				if (shouldrefresh) {
					window.history.replaceState(null, null, window.location.href);
					document.location.reload();
				}
			}, 2500);
		});
	</script>
	<title>Director</title>
</head>
<body class="m-5">
	<div class="container text-center">
		<form method="post" action="">
			<input type="text" name="info" class="form-control stoprefresh" value="%s">
		</form>
	</div>
	<div class="d-flex flex-wrap justify-content-center align-content-stretch">
%s
	</div>
	<form id="form" method="post" action=""></form>
</body>
</html>`

const currspeakerborder = "border-success border-5"
const srtre = `^srt://0\.0\.0\.0:[0-9]{1,5}\?mode=listener&latency=200000&passphrase=([a-zA-Z0-9]+)&pbkeylen=32$`
const srtcallerf = "srt://SERVERADDRESS:%d?mode=caller&latency=200000&passphrase=%s&pbkeylen=32"
const srtlistenerf = "srt://0.0.0.0:%d?mode=listener&latency=200000&passphrase=%s&pbkeylen=32"
const srtfirstport = 10000
const passwdlen = 12
const speakerscenef = "Speaker %d"
const srtinputf = speakerscenef + " SRT"
const speakerscenere = "^Speaker ([0-9]+)$"
const infoscene = "Info"
const infoinput = infoscene + " text"

var page atomic.Value
var infotext atomic.Value
var currspeaker atomic.Int64
var infouuid string
var mu sync.Mutex
var client *goobs.Client

type speaker struct {
	scene string
	input string
	itemf string
	item  string
}

var speakers []speaker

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
	curri := int(currspeaker.Load())
	mu.Lock()
	for i, v := range speakers {
		if v.scene == "" {
			items.WriteString(fmt.Sprintf(addbtnf, i))
		} else {
			curr := ""
			if i == curri {
				curr = currspeakerborder
			}
			items.WriteString(fmt.Sprintf(v.item, curr))
		}
	}
	mu.Unlock()
	items.WriteString(fmt.Sprintf(addbtnf, "last"))
	page.Store(fmt.Sprintf(pagef, infotext.Load().(string), items.String()))
}

var killmetest bool = false

func getscreenshots() {
	for {
		mu.Lock()
		for i, v := range speakers {
			if v.scene == "" {
				continue
			}

			screenparams := goobs_sources.NewGetSourceScreenshotParams().WithSourceUuid(v.scene).WithImageCompressionQuality(-1).WithImageFormat("png")
			screenshot, err := client.Sources.GetSourceScreenshot(screenparams)
			if err != nil {
				log.Fatal(err)
			}

			/*
				statusparams := goobs_mediainputs.NewGetMediaInputStatusParams().WithInputName(v.input)
				status, err := client.MediaInputs.GetMediaInputStatus(statusparams)
				if err != nil {
					log.Fatal(err)
				}
			*/

			speakers[i].item = fmt.Sprintf(v.itemf, screenshot.ImageData)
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
	} else if i < 0 || i >= len(speakers) || speakers[i].scene != "" {
		mu.Unlock()
		return
	}

	scenename := fmt.Sprintf(speakerscenef, i)
	sceneparams := goobs_scenes.NewCreateSceneParams().WithSceneName(scenename)
	newscene, err := client.Scenes.CreateScene(sceneparams)
	if err != nil {
		log.Fatal(err)
	}

	passwd := randompasswd(passwdlen)
	input := fmt.Sprintf(srtinputf, i)
	settings := make(map[string]any)
	settings["is_local_file"] = false
	settings["input"] = fmt.Sprintf(srtlistenerf, srtfirstport+i, passwd)
	settings["input_format"] = "mpegts"
	settings["restart_on_activate"] = false
	inputparams := goobs_inputs.NewCreateInputParams().WithInputKind("ffmpeg_source").WithInputName(input).WithInputSettings(settings).WithSceneUuid(newscene.SceneUuid)
	_, err = client.Inputs.CreateInput(inputparams)
	if err != nil {
		log.Fatal(err)
	}

	itemparams := goobs_sceneitems.NewCreateSceneItemParams().WithSceneUuid(newscene.SceneUuid).WithSourceUuid(infouuid)
	_, err = client.SceneItems.CreateSceneItem(itemparams)
	if err != nil {
		log.Fatal(err)
	}

	s := speaker{
		scene: newscene.SceneUuid,
		input: input,
		itemf: fmt.Sprintf(itemf, i, scenename, fmt.Sprintf(srtcallerf, srtfirstport+i, passwd), i)}
	// getscreenshots might not have been called yet
	s.item = fmt.Sprintf(s.itemf, "")

	if index == -1 {
		speakers = append(speakers, s)
	} else {
		speakers[i] = s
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
			case "add":
				if val == "last" {
					add(-1)
				} else {
					if index, err := strconv.Atoi(val); err == nil {
						add(index)
					}
				}
			case "remove":
				if index, err := strconv.Atoi(val); err == nil {
					mu.Lock()
					if index >= 0 && index < len(speakers) {
						inputparams := goobs_inputs.NewRemoveInputParams().WithInputName(speakers[index].input)
						_, err := client.Inputs.RemoveInput(inputparams)
						if err != nil {
							mu.Unlock()
							http.Error(w, err.Error(), http.StatusInternalServerError)
							return
						}
						sceneparams := goobs_scenes.NewRemoveSceneParams().WithSceneUuid(speakers[index].scene)
						_, err = client.Scenes.RemoveScene(sceneparams)
						if err != nil {
							mu.Unlock()
							http.Error(w, err.Error(), http.StatusInternalServerError)
							return
						}
						speakers[index] = speaker{}
						var i int
						for i = len(speakers) - 1; i >= 0; i-- {
							if speakers[i].scene != "" {
								break
							}
						}
						speakers = speakers[:i+1]
					}
					mu.Unlock()
					render()
				}
			case "change":
				if index, err := strconv.Atoi(val); err == nil {
					mu.Lock()
					if index >= 0 && index < len(speakers) {
						params := goobs_scenes.NewSetCurrentProgramSceneParams().WithSceneUuid(speakers[index].scene)
						_, err := client.Scenes.SetCurrentProgramScene(params)
						if err != nil {
							mu.Unlock()
							http.Error(w, err.Error(), http.StatusInternalServerError)
							return
						}
						currspeaker.Store(int64(index))
					}
					mu.Unlock()
					render()
				}
			case "info":
				infotext.Store(val)
				settings := make(map[string]any)
				settings["text"] = val
				params := goobs_inputs.NewSetInputSettingsParams().WithInputName(infoinput).WithInputSettings(settings)
				mu.Lock()
				_, err := client.Inputs.SetInputSettings(params)
				mu.Unlock()
				if err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				render()
			}

			log.Printf("Action: %-6s => %s", k, val)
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
	rescene := regexp.MustCompile(speakerscenere)
	resrt := regexp.MustCompile(srtre)
	i := 0
	currspeaker.Store(-1)
	for _, v := range list.Scenes {
		if v.SceneName == infoscene {
			infouuid = v.SceneUuid
			log.Print("Info scene UUID: ", infouuid)
			continue
		}

		match := rescene.FindStringSubmatch(v.SceneName)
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

		if v.SceneUuid == list.CurrentProgramSceneUuid {
			currspeaker.Store(int64(i))
			log.Print(v.SceneName, " is the current scene")
		}

		input := fmt.Sprintf(srtinputf, i)
		params := goobs_inputs.NewGetInputSettingsParams().WithInputName(input)
		settings, err := client.Inputs.GetInputSettings(params)
		if err != nil {
			log.Fatal(err)
		}

		match = resrt.FindStringSubmatch(settings.InputSettings["input"].(string))
		if match == nil {
			log.Fatal("I ain't fixing that")
		}

		speakers = append(speakers, speaker{
			scene: v.SceneUuid,
			input: input,
			itemf: fmt.Sprintf(itemf, i, v.SceneName, fmt.Sprintf(srtcallerf, srtfirstport+i, match[1]), i)})
		i++
	}

	if infouuid == "" {
		log.Fatal("Static info scene not found")
	}

	params := goobs_inputs.NewGetInputSettingsParams().WithInputName(infoinput)
	settings, err := client.Inputs.GetInputSettings(params)
	if err != nil {
		log.Fatal(err)
	}
	infotext.Store(settings.InputSettings["text"].(string))
	log.Print("Loaded info text: ", infotext.Load().(string))

	page.Store("")
	go getscreenshots()

	http.HandleFunc("/director", handler)
	log.Print("Starting listening...")
	log.Fatal(http.ListenAndServe("localhost:31337", nil))
}
