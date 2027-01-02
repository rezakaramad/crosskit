// Package controller registers the controllers of provider-slack.
package controller

import (
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/crossplane/crossplane-runtime/v2/pkg/controller"

	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/connect"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/controller/channel"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/controller/channelmember"
	"github.com/rezakaramad/crosskit/providers/provider-slack/internal/controller/config"
)

// SetupGated creates all provider-slack controllers with safe-start support
// and adds them to the supplied manager.
func SetupGated(mgr ctrl.Manager, o controller.Options, so connect.Options) error {
	if err := config.Setup(mgr, o); err != nil {
		return err
	}
	if err := channel.SetupGated(mgr, o, so); err != nil {
		return err
	}
	return channelmember.SetupGated(mgr, o, so)
}
