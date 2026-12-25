//go:build !linux

package server

import "errors"

func detectDockerNetwork() (DockerNetwork, error) {
	return DockerNetwork{}, errors.ErrUnsupported
}
