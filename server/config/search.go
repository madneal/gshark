package config

type Search struct {
	SubdomainWordList   string `mapstructure:"subdomain-wordlist" json:"subdomain-wordlist" yaml:"subdomain-wordlist"`
	GitlabDiscoverPages int    `mapstructure:"gitlab-discover-pages" json:"gitlab-discover-pages" yaml:"gitlab-discover-pages"`
	GitlabBatchSize     int    `mapstructure:"gitlab-batch-size" json:"gitlab-batch-size" yaml:"gitlab-batch-size"`
	SourcegraphURL      string `mapstructure:"sourcegraph-url" json:"sourcegraph-url" yaml:"sourcegraph-url"`
	SourcegraphToken    string `mapstructure:"sourcegraph-token" json:"sourcegraph-token" yaml:"sourcegraph-token"`
	HackerOneUsername   string `mapstructure:"hackerone-username" json:"hackeroneUsername" yaml:"hackerone-username"`
	HackerOneToken      string `mapstructure:"hackerone-token" json:"hackeroneToken" yaml:"hackerone-token"`
	BountyFeedURL       string `mapstructure:"bounty-feed-url" json:"bountyFeedUrl" yaml:"bounty-feed-url"`
}
