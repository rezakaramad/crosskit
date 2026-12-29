package resources

import (
	inputv1beta1 "github.com/rezakaramad/crosskit/functions/xappregistration/input/v1beta1"
	"github.com/rezakaramad/crosskit/modules/composer"
	xappregistrationv1beta1 "github.com/rezakaramad/crosskit/types/xappregistration/v1beta1"
)

// XContext is the concrete FunctionContext for this function.
type XContext = composer.FunctionContext[*xappregistrationv1beta1.XAppRegistration, *inputv1beta1.Input]

// XComposer is the concrete BaseComposer for this function.
type XComposer = composer.BaseComposer[*xappregistrationv1beta1.XAppRegistration, *inputv1beta1.Input]
