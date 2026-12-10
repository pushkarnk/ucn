package tester

import (
	"errors"

	"github.com/pushkarnk/ucn/src/util"
)

func RunTests(config util.UcnConfig) (err error) {
	containerName := config.Name + "-" + config.Version + "-test"
	imageName := config.Name + "-test"
	if err := util.DockerRun(containerName, imageName, config.Version, config); err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, util.DockerRemove(containerName))
	}()
	return util.DockerExec(containerName, config, util.TestCmd, 0)
}
