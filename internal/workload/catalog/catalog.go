// Package catalog describes the adapters already available to the controller.
package catalog

import (
	"grid.local/grid/internal/project"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/dataset"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/predefined"
	"grid.local/grid/internal/workload/pythonjob"
	"grid.local/grid/internal/workload/renderjob"
	"grid.local/grid/internal/workload/sciencejob"
	"grid.local/grid/internal/workload/videojob"
)

const ProjectBundle = "project-package"

func nativeDefinition(name, id string) workload.AdapterDefinition {
	return workload.AdapterDefinition{Adapter: workload.AdapterVersion{Name: name, Version: 1}, Category: workload.CCPP,
		ExecutionID: id, Environment: workload.LinuxContainer, InputKind: ProjectBundle, OutputKind: workload.JobArtifact, RequiresApproval: true}
}

var builtins = []workload.AdapterDefinition{
	definition("dataset.lines", dataset.Name, workload.DatasetObject, workload.LineCount, false),
	definition("dataset.predefined", predefined.Name, workload.ManagedDataset, workload.JobArtifact, false),
	definition("grid.cpu", project.Runtime, workload.ManagedDataset, workload.JobArtifact, true),
	nativeDefinition("grid.c", nativejob.C), nativeDefinition("grid.cpp", nativejob.CPP),
	{Adapter: workload.AdapterVersion{Name: "grid.java", Version: 1}, Category: workload.Java,
		ExecutionID: javajob.Name, Environment: workload.LinuxContainer, InputKind: ProjectBundle, OutputKind: workload.JobArtifact, RequiresApproval: true},
	{Adapter: workload.AdapterVersion{Name: "grid.python", Version: 1}, Category: workload.Python,
		ExecutionID: pythonjob.Name, Environment: workload.LinuxContainer, InputKind: workload.ManagedDataset, AlternateInputKind: ProjectBundle, OutputKind: workload.JobArtifact, RequiresApproval: true},
	{Adapter: workload.AdapterVersion{Name: "grid.build", Version: 1}, Category: workload.SoftwareBuild,
		ExecutionID: buildjob.Name, Environment: workload.LinuxContainer, InputKind: ProjectBundle, OutputKind: workload.JobArtifact, RequiresApproval: true},
	{Adapter: workload.AdapterVersion{Name: "grid.video", Version: 1}, Category: workload.VideoProcessing, ExecutionID: videojob.Name, Environment: workload.LinuxContainer, InputKind: videojob.InputKind, OutputKind: workload.JobArtifact, RequiresApproval: true},
	{Adapter: workload.AdapterVersion{Name: "grid.scientific", Version: 1}, Category: workload.ScientificComputing, ExecutionID: sciencejob.Name, Environment: workload.LinuxContainer, InputKind: sciencejob.InputKind, OutputKind: "scientific-result", RequiresApproval: true},
	{Adapter: workload.AdapterVersion{Name: "grid.render", Version: 1}, Category: workload.Rendering, ExecutionID: renderjob.Name, Environment: workload.LinuxContainer, InputKind: renderjob.InputKind, OutputKind: workload.JobArtifact, RequiresApproval: true},
}

func definition(name, id, input, output string, approval bool) workload.AdapterDefinition {
	return workload.AdapterDefinition{
		Adapter: workload.AdapterVersion{Name: name, Version: 1}, Category: workload.DatasetProcessing,
		ExecutionID: id, Environment: workload.LinuxContainer, InputKind: input, OutputKind: output, RequiresApproval: approval,
	}
}

var Registry = func() workload.Registry {
	r, err := workload.NewRegistry(builtins...)
	if err != nil {
		panic(err)
	}
	return r
}()

func ForExecution(id string) (workload.AdapterDefinition, bool) {
	for _, d := range builtins {
		if d.ExecutionID == id {
			return d, true
		}
	}
	return workload.AdapterDefinition{}, false
}
