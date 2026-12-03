package domain

type DeploymentTopology struct {
	Lines   []DeploymentLine   `json:"lines"`
	Targets []DeploymentTarget `json:"targets"`
}

type DeploymentLine struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Stages []DeploymentStage `json:"stages"`
}

type DeploymentStage struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Kind             string `json:"kind"`
	TargetID         string `json:"targetId,omitempty"`
	UpstreamTargetID string `json:"upstreamTargetId,omitempty"`
}

type DeploymentTarget struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Environment   string    `json:"environment"`
	SuccessBranch string    `json:"successBranch,omitempty"`
	CI            *TargetCI `json:"ci,omitempty"`
}
