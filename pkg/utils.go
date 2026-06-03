package pkg

import (
	"fmt"
	"math"
	"strings"

	"k8s.io/apimachinery/pkg/api/resource"
)

var UserName = "ORION"

const (
	UserNameEnvName = "OPT_UNAME"
	OrionUserName   = "ORION"
)

func SetUserNameFromEnv(k string, v string) {
	if k == UserNameEnvName && v != "" {
		UserName = v
	}
}

func UserNameReplace(str string) string {
	return strings.Replace(str, OrionUserName, strings.ToTitle(UserName), -1)
}

func VirtaitechReplace(str string) string {
	if strings.ToLower(UserName) == "orion" {
		return str
	}
	return strings.Replace(str, "virtaitech", strings.ReplaceAll(strings.ToLower(UserName), "_", "-"), -1)
}

func HandleMemValue(quantity *resource.Quantity, unit int) (bool, error) {
	if quantity.Format == resource.BinarySI {
		unitQuantity, err := resource.ParseQuantity(fmt.Sprintf("%dMi", unit))
		if err != nil {
			return false, fmt.Errorf("failed to parse Gmem unit quantity: %w", err)
		}
		newQuantityVal := int64(math.Floor(float64(quantity.Value()) / float64(unitQuantity.Value())))
		quantity.Set(newQuantityVal)
		return true, nil
	}
	return false, nil
}
