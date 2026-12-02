// Package bg — картинки для фона чатов, встроенные в приложение.
package bg

import "embed"

//go:embed *.png
var files embed.FS

type Texture struct {
	ID, Label, file string
}

const Default = "paper"

func Textures() []Texture {
	return []Texture{
		{Default, "Хлопковая бумага", "Seamless pressed cotton rag texture-1.png"},
		{"linen", "Мягкий лён", "Seamless soft gray linen weave-2.png"},
		{"limestone", "Известняк", "Seamless grayscale limestone texture-3.png"},
		{"leather", "Мелкозернистая кожа", "Seamless grayscale worn leather grain-4.png"},
		{"weathered-leather", "Состаренная кожа", "Square monochrome weathered leather texture.png"},
	}
}

func Read(id string) ([]byte, error) {
	for _, t := range Textures() {
		if t.ID == id {
			return files.ReadFile(t.file)
		}
	}
	return nil, nil
}
