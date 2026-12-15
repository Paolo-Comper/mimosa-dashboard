package web

import "embed"

// Assets contiene la dashboard servita dal binario.
//
//go:embed index.html styles.css
//go:embed src/*.js
//go:embed src/vendor/*
//go:embed res/LogoMarconi.png res/LogoOsservatorioUrbino.png res/LogoUniversitaDiUrbino.png res/LogoMimosa.png
var Assets embed.FS
