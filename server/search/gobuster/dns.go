package gobuster

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/madneal/gshark/global"
	"github.com/madneal/gshark/model"
	"github.com/madneal/gshark/service"
	"go.uber.org/zap"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

const dnsRequestTimeout = 30 * time.Second

func preRun(ctx context.Context, domain string) error {
	guid := uuid.New()
	_, err := dnsLookup(ctx, fmt.Sprintf("%s.%s", guid, domain))
	if err == nil {
		return errors.New("wildcard DNS detected for domain: " + domain)
	}
	return nil
}

func getWordlist(wordlistFile string) (*os.File, *bufio.Scanner, error) {
	if wordlistFile == "" {
		return nil, nil, errors.New("has not provide wordlistFile")
	}
	wordlist, err := os.Open(wordlistFile)
	if err != nil {
		return nil, nil, err
	}
	return wordlist, bufio.NewScanner(wordlist), nil
}

func dnsLookup(ctx context.Context, domain string) ([]string, error) {
	lookupCtx, cancel := context.WithTimeout(ctx, dnsRequestTimeout)
	defer cancel()
	var resolver net.Resolver
	return resolver.LookupHost(lookupCtx, domain)
}

func RunDNS(ctx context.Context, domain string) {
	if err := preRun(ctx, domain); err != nil {
		global.GVA_LOG.Error("preRun error", zap.Error(err))
		return
	}
	var workerGroup sync.WaitGroup
	workerGroup.Add(10)
	wordChan := make(chan string, 10)
	for i := 0; i < 10; i++ {
		go worker(ctx, domain, wordChan, &workerGroup)
	}

	wordlistFile, scanner, err := getWordlist(global.GVA_CONFIG.Search.SubdomainWordList)
	if err != nil {
		fmt.Println(err)
		return
	}
	defer wordlistFile.Close()
Scan:
	for scanner.Scan() {
		select {
		case <-ctx.Done():
			break Scan
		default:
			word := scanner.Text()
			wordChan <- word
		}
	}
	close(wordChan)
	workerGroup.Wait()
}

func worker(ctx context.Context, domain string, wordChan <-chan string, wg *sync.WaitGroup) {
	defer wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case word, ok := <-wordChan:
			if !ok {
				return
			}
			wordCleaned := strings.TrimSpace(word)
			err := run(ctx, wordCleaned, domain)
			if err != nil {
				fmt.Println(err)
			}
		}
	}
}

func run(ctx context.Context, word, domain string) error {
	subdomain := fmt.Sprintf("%s.%s", word, domain)

	_, err := dnsLookup(ctx, subdomain)
	if err == nil {
		result := model.Subdomain{
			Domain:    domain,
			Subdomain: subdomain,
			Status:    0,
		}
		err = service.CreateSubdomain(result)
		if err != nil {
			return err
		}
	}
	return err
}

func RunTask() model.ScanOutcome {
	err, rules := service.GetValidRulesByType("domain")
	if err != nil {
		global.GVA_LOG.Error("get subdomain rules error", zap.Any("error", err))
		return model.ScanFailed("Failed to load domain rules: " + err.Error())
	}
	if len(rules) == 0 {
		message := "No enabled domain rules; provider skipped"
		global.GVA_LOG.Info(message)
		return model.ScanSkipped(message)
	}
	for _, rule := range rules {
		start := time.Now()
		domain := rule.Content
		RunDNS(context.Background(), domain)
		fmt.Printf("Complete the scan of domain %s, cost %v\n", domain, time.Since(start))
	}
	return model.ScanSuccess(fmt.Sprintf("Completed %d domain rules", len(rules)))
}
