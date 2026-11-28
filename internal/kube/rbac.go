package kube

import (
	"context"
	"fmt"
	"sort"
	"strings"

	authorizationv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// AccessRule describes one permission entry returned by SelfSubjectRulesReview.
type AccessRule struct {
	APIGroups       string
	Resources       string
	Verbs           string
	ResourceNames   string
	NonResourceURLs string
}

// SelfSubjectRules queries Kubernetes SelfSubjectRulesReview for namespace
// (or cluster-wide when namespace is empty / "default" fallback).
func (c *Connection) SelfSubjectRules(ctx context.Context, namespace string) ([]AccessRule, bool, error) {
	if namespace == "" {
		namespace = "default"
	}
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	review := &authorizationv1.SelfSubjectRulesReview{
		Spec: authorizationv1.SelfSubjectRulesReviewSpec{
			Namespace: namespace,
		},
	}
	resp, err := c.client.AuthorizationV1().SelfSubjectRulesReviews().Create(ctx, review, metav1.CreateOptions{})
	if err != nil {
		return nil, false, fmt.Errorf("check RBAC rules in %s: %w", namespace, err)
	}
	rules := make([]AccessRule, 0, len(resp.Status.ResourceRules)+len(resp.Status.NonResourceRules))
	for _, r := range resp.Status.ResourceRules {
		groups := strings.Join(r.APIGroups, ",")
		if groups == "" {
			groups = "core"
		}
		rules = append(rules, AccessRule{
			APIGroups:     groups,
			Resources:     orNone(strings.Join(r.Resources, ", ")),
			Verbs:         orNone(strings.Join(r.Verbs, ", ")),
			ResourceNames: strings.Join(r.ResourceNames, ", "),
		})
	}
	for _, nr := range resp.Status.NonResourceRules {
		rules = append(rules, AccessRule{
			NonResourceURLs: strings.Join(nr.NonResourceURLs, ", "),
			Verbs:           orNone(strings.Join(nr.Verbs, ", ")),
		})
	}
	sort.Slice(rules, func(i, j int) bool {
		if rules[i].Resources != rules[j].Resources {
			return rules[i].Resources < rules[j].Resources
		}
		return rules[i].NonResourceURLs < rules[j].NonResourceURLs
	})
	return rules, resp.Status.Incomplete, nil
}
