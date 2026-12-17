package main

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"math/rand"
	"os"
	"strconv"
	"strings"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/honeycombio/agentless-integrations-for-aws/common"
	"github.com/honeycombio/honeytail/httime"
	"github.com/honeycombio/honeytail/parsers"
	"github.com/honeycombio/libhoney-go"
	"github.com/sirupsen/logrus"
)

// Response is a simple structured response
type Response struct {
	Ok      bool   `json:"ok"`
	Message string `json:"message"`
}

var parser parsers.LineParser
var parserType, timeFieldName, timeFieldFormat, env string
var matchPatterns, filterPatterns []string
var bufferSize uint
var forceGunzip bool
var renameFields = map[string]string{}

type lineFilterRule struct {
	Prefix             string   `json:"Prefix"`
	MatchLinePatterns  []string `json:"MatchLinePatterns"`
	FilterLinePatterns []string `json:"FilterLinePatterns"`
}

func (r lineFilterRule) NotEmpty() bool {
	if r.Prefix != "" {
		return false
	}
	if len(r.MatchLinePatterns) > 0 && len(r.FilterLinePatterns) > 0 {
		return false
	}
	foundPatterns := false
	for _, pattern := range r.MatchLinePatterns {
		if pattern != "" {
			foundPatterns = true
		}
	}
	for _, pattern := range r.FilterLinePatterns {
		if pattern != "" {
			foundPatterns = true
		}
	}
	return foundPatterns
}

type sampleRateRule struct {
	Prefix     string `json:"Prefix"`
	SampleRate uint   `json:"SampleRate"`
}

var sampleRateRules []sampleRateRule
var lineFilterRules []lineFilterRule

func Handler(ctx context.Context, request events.S3Event) (Response, error) {
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(os.Getenv("AWS_REGION")))
	if err != nil {
		return Response{}, err
	}
	svc := s3.NewFromConfig(awsCfg)

	linesRead, linesKept := 0, 0

	for _, record := range request.Records {
		if filterKey(record.S3.Object.Key, matchPatterns, filterPatterns) {
			logrus.WithFields(logrus.Fields{
				"key":             record.S3.Object.Key,
				"match_patterns":  matchPatterns,
				"filter_patterns": filterPatterns,
			}).Info("key doesn't match specified patterns, skipping")
			continue
		}

		reader, err := getReaderForKey(ctx, svc, record.S3.Bucket.Name, record.S3.Object.Key)
		if err != nil {
			continue
		}

		scanner := bufio.NewScanner(reader)
		buffer := make([]byte, bufferSize)
		scanner.Buffer(buffer, int(bufferSize))
		sampleRate := common.GetSampleRate()
		for scanner.Scan() {
			linesRead++
			if linesRead%10000 == 0 {
				logrus.WithFields(logrus.Fields{
					"lines_read": linesRead,
					"lines_kept": linesKept,
					"key":        record.S3.Object.Key,
				}).Info("parser checkpoint")
			}

			sampleRateForLine := sampleRate

			for _, rule := range sampleRateRules {
				if rule.Prefix != "" && strings.HasPrefix(record.S3.Object.Key, rule.Prefix) {
					// not worried about having `0` here because that is checked at parse time
					sampleRateForLine = rule.SampleRate
					break
				}
			}

			if sampleRateForLine != 1 && rand.Intn(int(sampleRateForLine)) != 0 {
				// Pre-sample before even attempting to parse line.
				continue
			}

			// Not sure how sample rates and line patterns should be handled
			line := scanner.Text()
			for _, rule := range lineFilterRules {
				if rule.Prefix != "" && strings.HasPrefix(record.S3.Object.Key, rule.Prefix) {
					if filterKey(line, rule.MatchLinePatterns, rule.FilterLinePatterns) { // should be false if not filtered
						line = "" // empty the line so it continues the outer loop
					}
					break // exit the inner loop because it matched the rule.
				}
			}
			if line == "" { // skip the rest of the outter loop
				continue
			}
			// decided to keep the line
			linesKept++

			parsedLine, err := parser.ParseLine(line)
			if err != nil || len(parsedLine) == 0 {
				logrus.WithError(err).WithField("line", scanner.Text()).
					Warn("failed to parse line")
				common.WriteErrorEvent(err, "parse error", map[string]interface{}{
					"meta.raw_message": scanner.Text(),
				})
				continue
			}

			// handle XRay formatted trace id
			if tmp, ok := parsedLine["trace_id"]; ok {
				parseXRayTraceID(tmp.(string), parsedLine)
			}

			for k, v := range renameFields {
				if tmp, ok := parsedLine[k]; ok {
					parsedLine[v] = tmp
					delete(parsedLine, k)
				}
			}

			hnyEvent := libhoney.NewEvent()
			hnyEvent.SampleRate = sampleRateForLine

			timestamp := httime.GetTimestamp(parsedLine, timeFieldName, timeFieldFormat)
			hnyEvent.Timestamp = timestamp

			// convert ints and floats if necessary
			if parserType != "json" {
				hnyEvent.Add(common.ConvertTypes(parsedLine))
			} else {
				hnyEvent.Add(parsedLine)
			}

			hnyEvent.AddField("aws.s3.bucket", record.S3.Bucket.Name)
			hnyEvent.AddField("aws.s3.object", record.S3.Object.Key)
			hnyEvent.AddField("env", env)
			fields := hnyEvent.Fields()
			for _, field := range common.GetFilterFields() {
				delete(fields, field)
			}
			// Sampling is done in the parser for greater efficiency
			hnyEvent.SendPresampled()
		}

		if scanner.Err() != nil {
			logrus.WithError(scanner.Err()).WithField("key", record.S3.Object.Key).
				Error("s3 read of object ended early due to error")
		}
	}
	logrus.WithFields(logrus.Fields{
		"lines_read":   linesRead,
		"lines_kept":   linesKept,
		"record_count": len(request.Records),
	}).Info("parser completed")

	libhoney.Flush()

	return Response{
		Ok:      true,
		Message: "ok",
	}, nil
}

func parseSampleRateRules(input []byte) ([]sampleRateRule, error) {
	var result []sampleRateRule
	err := json.Unmarshal(input, &result)
	if err != nil {
		return nil, err
	}

	for i, _ := range result {
		if result[i].SampleRate == 0 {
			result[i].SampleRate = 1
		}
	}

	return result, nil
}

func initSamplingRules() error {
	rulesRaw := os.Getenv("SAMPLE_RATE_RULES")
	logrus.WithField("SAMPLE_RATE_RULES", rulesRaw).Info("Got sample rate rules")

	if rulesRaw == "" {
		return nil
	}

	var err error
	sampleRateRules, err = parseSampleRateRules([]byte(rulesRaw))
	return err
}

func parseLineFilterRules(input []byte) ([]lineFilterRule, error) {
	var result []lineFilterRule
	err := json.Unmarshal(input, &result)
	return result, err
}

func initLineFilterRules() error {
	rulesRaw := os.Getenv("LINE_FILTER_RULES")

	if rulesRaw == "" {
		return nil
	}
	logrus.WithField("LINE_FILTER_RULES", rulesRaw).Info("Got line filter rules")

	lineFilterRules, err := parseLineFilterRules([]byte(rulesRaw))
	if err != nil {
		return err
	}
	if len(lineFilterRules) == 0 {
		logrus.Error("Rules are empty, probably invalid JSON")
		return nil
	}

	// remove any empty rules
	for i := range lineFilterRules {
		if !lineFilterRules[i].NotEmpty() {
			lineFilterRules = append(lineFilterRules[:i], lineFilterRules[i+1:]...)
		}
	}

	for i := range lineFilterRules {
		// ensure there's a match pattern in a rule that has none.
		if lineFilterRules[i].MatchLinePatterns == nil || len(lineFilterRules[i].MatchLinePatterns) == 0 {
			lineFilterRules[i].MatchLinePatterns = []string{".*"}
		}
	}

	return err
}

func main() {
	var err error
	if err = common.InitHoneycombFromEnvVars(); err != nil {
		logrus.WithError(err).
			Fatal("Unable to initialize libhoney with the supplied environment variables")
		return
	}

	if err = initSamplingRules(); err != nil {
		logrus.WithError(err).
			Fatalf("unable to parse sampling rate rules: %v", err)
		return
	}

	if err = initLineFilterRules(); err != nil {
		logrus.WithError(err).
			Fatalf("unable to parse line filter rules: %v", err)
		return
	}

	defer libhoney.Close()

	parserType = os.Getenv("PARSER_TYPE")
	parser, err = common.ConstructParser(parserType)
	if err != nil {
		logrus.WithError(err).WithField("parser_type", parserType).
			Fatal("unable to construct parser")
		return
	}
	common.AddUserAgentMetadata("s3", parserType)

	env = os.Getenv("ENVIRONMENT")

	// try to set some reasonable defaults if we know the parser type
	// having these unset is okay, as httime will try to figure it out.
	timeFieldName = os.Getenv("TIME_FIELD_NAME")
	if timeFieldName == "" {
		switch parserType {
		case "cloudfront":
			timeFieldName = "datetime"
		case "elb", "alb":
			timeFieldName = "timestamp"
		case "vpc-flow":
			timeFieldName = "start_time"
		}
	}

	timeFieldFormat = os.Getenv("TIME_FIELD_FORMAT")
	if timeFieldFormat == "" {
		switch parserType {
		case "cloudfront":
			timeFieldFormat = "2006-01-02\t15:04:05"
		case "elb", "alb":
			timeFieldFormat = "2006-01-02T15:04:05.9999Z"
		case "vpc-flow":
			timeFieldFormat = "%s(%L)?" // honeytail/httime.UnixTimestampFmt
		}
	}

	matchPatterns = []string{".*"}
	filterPatterns = []string{}
	bufferSize = 1024 * 64
	if os.Getenv("MATCH_PATTERNS") != "" {
		matchPatterns = strings.Split(os.Getenv("MATCH_PATTERNS"), ",")
	}
	if os.Getenv("FILTER_PATTERNS") != "" {
		filterPatterns = strings.Split(os.Getenv("FILTER_PATTERNS"), ",")
	}
	if os.Getenv("BUFFER_SIZE") != "" {
		size, err := strconv.Atoi(os.Getenv("BUFFER_SIZE"))
		if err != nil {
			logrus.WithField("buffer_size", os.Getenv("BUFFER_SIZE")).Error("could not parse BUFFER_SIZE env variable into an int, defaulting to 64KiB")
		} else {
			bufferSize = uint(size)
		}
	}
	if strings.ToLower(os.Getenv("FORCE_GUNZIP")) == "true" {
		forceGunzip = true
	}

	if os.Getenv("RENAME_FIELDS") != "" {
		renameFieldsConfig := strings.Split(os.Getenv("RENAME_FIELDS"), ",")
		for _, kv := range renameFieldsConfig {
			kvPair := strings.Split(kv, "=")

			if len(kvPair) != 2 {
				logrus.WithField("arg", kv).
					Error("Invalid RENAME_FIELD entry. Should be format 'before=after' ")
				continue
			}

			renameFields[kvPair[0]] = kvPair[1]
		}
	}

	lambda.Start(Handler)
}

func parseXRayTraceID(traceID string, m map[string]interface{}) {
	if strings.Contains(traceID, "Root=") {
		parts := strings.Split(traceID, ";")
		for _, p := range parts {
			key, val, found := strings.Cut(p, "=")
			if !found {
				continue
			}
			switch key {
			case "Root":
				m["trace_id"] = val
			case "Self":
				m["trace_id.self"] = val
			case "Parent":
				m["trace_id.parent"] = val
			case "Sampled":
				m["trace_id.sampling_decision"] = val
			default:
				m["headers."+key] = val
			}
		}
	}
}

func getReaderForKey(ctx context.Context, svc *s3.Client, bucket, key string) (io.ReadCloser, error) {
	body, err := getObjectBody(ctx, svc, bucket, key)
	if err != nil {
		return nil, err
	}

	reader := body
	// getObjectBody decompresses objects whose Content-Encoding is gzip. Not everyone or everything properly sets the Content-Encoding
	// header on their S3 objects, so we could be trying to process gzipped objects and not know it.
	// Unfortunately, to work around this, the end-user will need to tell us that's what's happening with the FORCE_GZIP env variable.

	// What if there is a mix of gzipped objects and non-gzipped objects? The only way to know is
	// to attempt to uncompress the object and see if it's gzipped. Unfortunately, this causes us to eat part of
	// the object Body, so if we're wrong, we need to retry.
	if forceGunzip {
		reader, err = gzip.NewReader(body)
		if err == nil {
			return reader, nil
		} else if err == gzip.ErrHeader {
			logrus.WithError(err).WithField("key", key).
				Warn("not a gzipped object, retrying without gzip")
		} else {
			logrus.WithError(err).WithField("key", key).
				Warn("unable to create gzip reader for object")
			return nil, err
		}
		// clean up resources - this body no good now that we've called Read
		// (we could optimize a way around this but Not Today)
		body.Close()

		// Retry fetching the object
		reader, err = getObjectBody(ctx, svc, bucket, key)
		if err != nil {
			return nil, err
		}
	}

	return reader, nil
}

// getObjectBody returns the object's body, decompressed when its Content-Encoding is gzip.
func getObjectBody(ctx context.Context, svc *s3.Client, bucket, key string) (io.ReadCloser, error) {
	resp, err := svc.GetObject(ctx, &s3.GetObjectInput{
		Bucket: &bucket,
		Key:    &key,
	})
	if err != nil {
		logrus.WithError(err).WithFields(logrus.Fields{
			"bucket": bucket,
			"key":    key,
		}).Warn("unable to get object from bucket")
		return nil, err
	}

	// s3.Client sends Accept-Encoding: identity, so Go's HTTP transport
	// leaves a gzip Content-Encoding for us to decode.
	if !strings.EqualFold(aws.ToString(resp.ContentEncoding), "gzip") {
		return resp.Body, nil
	}
	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		resp.Body.Close()
		logrus.WithError(err).WithField("key", key).
			Warn("unable to create gzip reader for object with gzip Content-Encoding")
		return nil, err
	}
	return gzipBody{Reader: gz, body: resp.Body}, nil
}

// gzipBody closes the S3 response body, which gzip.Reader.Close does not.
type gzipBody struct {
	*gzip.Reader
	body io.ReadCloser
}

func (g gzipBody) Close() error {
	return g.body.Close()
}
