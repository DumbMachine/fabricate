package stripe

import (
	"crypto/sha256"
	"encoding/base64"
	"math/big"
	"mime"
	"net/http"
	"net/url"
	"strings"
)

const alnum = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
const upperAlnum = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"

type formFields struct {
	values        map[string]string
	metadata      map[string]string
	metadataSet   bool
	metadataClear bool
}

func writeValues(r *http.Request) (url.Values, *queryFailure) {
	if r == nil {
		return url.Values{}, nil
	}
	values := url.Values{}
	for key, raw := range r.PostForm {
		values[key] = append([]string(nil), raw...)
	}
	for key, raw := range r.URL.Query() {
		if _, exists := values[key]; exists {
			return nil, fail(400, invalidRequest("You passed an array for this parameter: "+key+".", key))
		}
		values[key] = append([]string(nil), raw...)
	}
	return values, nil
}

func parseWriteForm(values url.Values, allowed map[string]struct{}) (formFields, *queryFailure) {
	out := formFields{values: map[string]string{}, metadata: map[string]string{}}
	for key, raw := range values {
		root, sub, nested := splitBracket(key)
		if _, ok := allowed[root]; !ok {
			name := root
			if !nested {
				name = key
			}
			if nested && sub == "" {
				name = root
			}
			if nested && sub != "" {
				name = key
			}
			return formFields{}, fail(400, invalidRequest("Received unknown parameter: "+name, name))
		}
		if root == "metadata" && nested {
			if sub == "" {
				return formFields{}, fail(400, invalidRequest("Received unknown parameter: "+key, key))
			}
			out.metadata[sub] = raw[len(raw)-1]
			out.metadataSet = true
			continue
		}
		if nested {
			return formFields{}, fail(400, invalidRequest("Received unknown parameter: "+key, key))
		}
		out.values[root] = raw[len(raw)-1]
		if root == "metadata" && raw[len(raw)-1] == "" {
			out.metadataClear = true
		}
	}
	if out.metadataClear && out.metadataSet {
		return formFields{}, fail(400, invalidRequest("Invalid metadata: must be either a string or a hash.", "metadata"))
	}
	if out.metadataClear {
		out.metadataSet = true
		out.metadata = map[string]string{}
	}
	return out, nil
}

func splitBracket(key string) (root, sub string, nested bool) {
	open := strings.IndexByte(key, '[')
	if open < 0 || !strings.HasSuffix(key, "]") || strings.Count(key, "[") != 1 {
		return key, "", false
	}
	return key[:open], key[open+1 : len(key)-1], true
}

func formContentType(r *http.Request) bool {
	header := r.Header.Get("Content-Type")
	if header == "" {
		return true
	}
	media, _, err := mime.ParseMediaType(header)
	if err != nil {
		return false
	}
	return media == "application/x-www-form-urlencoded"
}

func fingerprint(r *http.Request) string {
	return r.Method + " " + r.URL.Path + "?" + r.URL.Query().Encode() + "\n" + r.PostForm.Encode()
}

func apiKey(r *http.Request) (string, bool) {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if header == "" {
		return "", false
	}
	scheme, rest, found := strings.Cut(header, " ")
	if !found || rest == "" {
		return "", false
	}
	switch strings.ToLower(scheme) {
	case "bearer":
		return rest, true
	case "basic":
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(rest))
		if err != nil {
			return rest, true
		}
		user, _, _ := strings.Cut(string(decoded), ":")
		if user == "" {
			return "", false
		}
		return user, true
	default:
		return "", false
	}
}

func encodeID(raw, alphabet string, n int) string {
	sum := sha256.Sum256([]byte(raw))
	var i big.Int
	i.SetBytes(sum[:])
	base := big.NewInt(int64(len(alphabet)))
	out := make([]byte, n)
	for idx := n - 1; idx >= 0; idx-- {
		mod := new(big.Int)
		i.DivMod(&i, base, mod)
		out[idx] = alphabet[mod.Int64()]
	}
	return string(out)
}
