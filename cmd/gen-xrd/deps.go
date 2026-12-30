package main

import (
	// Blank imports keep type packages in go.mod so the schema extractor
	// can locate their source in the module cache at runtime.
	_ "github.com/rezakaramad/crosskit/types/xappregistration/v1beta1"
	_ "github.com/rezakaramad/crosskit/types/xtenantentra"
	_ "github.com/rezakaramad/crosskit/types/xtenantsso/v1beta1"
	_ "github.com/rezakaramad/crosskit/types/xwebapp"
)
