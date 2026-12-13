// Copyright 2023 Sylabs Inc. All rights reserved.
//
// SPDX-License-Identifier: Apache-2.0

package mutate

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"testing"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	crmutate "github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/static"
	"github.com/google/go-containerregistry/pkg/v1/types"
	"github.com/sebdah/goldie/v2"
)

func TestSquash(t *testing.T) {
	tests := []struct {
		name string
		base v1.Image
		s    layerSelector
	}{
		{
			name: "RootDirEntry",
			base: corpus.Image(t, "root-dir-entry"),
		},
		{
			name: "DockerManifest",
			base: corpus.Image(t, "hello-world-docker-v2-manifest"),
		},
		{
			name: "WhiteoutExplicitFile",
			base: corpus.Image(t, "whiteout-explicit-file"),
		},
		{
			name: "WhiteoutExplicitDir",
			base: corpus.Image(t, "whiteout-explicit-dir"),
		},
		{
			name: "WhiteoutOpaque",
			base: corpus.Image(t, "whiteout-opaque"),
		},
		{
			name: "WhiteoutOpaqueEnd",
			base: corpus.Image(t, "whiteout-opaque-end"),
		},
		{
			name: "HardLink1",
			base: corpus.Image(t, "hard-link-1"),
		},
		{
			name: "HardLink2",
			base: corpus.Image(t, "hard-link-2"),
		},
		{
			name: "HardLinkDelete1",
			base: corpus.Image(t, "hard-link-delete-1"),
		},
		{
			name: "HardLinkDelete2",
			base: corpus.Image(t, "hard-link-delete-2"),
		},
		{
			name: "HardLinkDelete3",
			base: corpus.Image(t, "hard-link-delete-3"),
		},
		{
			name: "HardLinkDelete4",
			base: corpus.Image(t, "hard-link-delete-4"),
		},
		{
			name: "HardLinkDeleteXattr",
			base: corpus.Image(t, "hard-link-delete-xattr"),
		},
		{
			name: "LayerSelector",
			base: corpus.Image(t, "hard-link-delete-4"),
			s:    rangeLayerSelector(0, 2),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b bytes.Buffer

			if err := squash(tt.base, tt.s, &b); err != nil {
				t.Fatal(err)
			}

			g := goldie.New(t,
				goldie.WithTestNameForDir(true),
				goldie.WithSubTestNameForDir(true),
			)

			g.Assert(t, "layer", b.Bytes())
			if tt.s == nil {
				b.Reset()
				if err := SquashTo(tt.base, &b); err != nil {
					t.Fatal(err)
				}
				g.Assert(t, "layer", b.Bytes())
			}
		})
	}
}

func TestSquashToTrailerError(t *testing.T) {
	// An empty image writes only the tar trailer when the writer is closed.
	pr, pw := io.Pipe()
	if err := pr.Close(); err != nil {
		t.Fatal(err)
	}
	if err := SquashTo(empty.Image, pw); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("want closed pipe writing tar trailer, got %v", err)
	}
}

func TestSquashStreamAfterCompleteEntry(t *testing.T) {
	// Squash visits the upper layer first. Its complete entry lets a reader
	// distinguish a clean end of archive from an error in the lower layer.
	var upper bytes.Buffer
	tw := tar.NewWriter(&upper)
	if err := tw.WriteHeader(&tar.Header{Name: "upper"}); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		name  string
		lower []byte
		want  error
	}{
		{"Valid", make([]byte, 1024), io.EOF},
		{"InvalidHeader", bytes.Repeat([]byte{1}, 1024), tar.ErrHeader},
	} {
		t.Run(tt.name, func(t *testing.T) {
			img, err := crmutate.AppendLayers(empty.Image,
				static.NewLayer(tt.lower, types.OCIUncompressedLayer),
				static.NewLayer(upper.Bytes(), types.OCIUncompressedLayer),
			)
			if err != nil {
				t.Fatal(err)
			}

			pr, pw := io.Pipe()
			defer pr.Close()

			go func() {
				pw.CloseWithError(squash(img, nil, pw))
			}()

			tr := tar.NewReader(pr)
			hdr, err := tr.Next()
			if err != nil {
				t.Fatal(err)
			}
			if hdr.Name != "upper" {
				t.Fatalf("first entry = %q, want upper", hdr.Name)
			}
			if _, err := tr.Next(); !errors.Is(err, tt.want) {
				t.Fatalf("reading past upper layer: got %v, want %v", err, tt.want)
			}
		})
	}
}
