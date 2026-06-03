package pkg

import (
	"testing"

	"k8s.io/apimachinery/pkg/api/resource"
)

func Test_handleMemValue(t *testing.T) {
	type args struct {
		memValue string
		gmemUnit int
	}
	tests := []struct {
		name    string
		args    args
		want    int64
		wantErr bool
	}{
		{
			args: args{
				memValue: "1024",
				gmemUnit: 1024,
			},
			want:    1024,
			wantErr: false,
		},
		// Ceil
		{
			args: args{
				memValue: "10Ki",
				gmemUnit: 1,
			},
			want:    0,
			wantErr: false,
		},
		{
			args: args{
				memValue: "100Ki",
				gmemUnit: 1,
			},
			want:    0,
			wantErr: false,
		},
		{
			args: args{
				memValue: "100k",
				gmemUnit: 1,
			},
			want:    100000,
			wantErr: false,
		},
		{
			args: args{
				memValue: "100000",
				gmemUnit: 1,
			},
			want:    100000,
			wantErr: false,
		},
		{
			args: args{
				memValue: "1024Mi",
				gmemUnit: 1024,
			},
			want:    1,
			wantErr: false,
		},
		{
			args: args{
				memValue: "1024M",
				gmemUnit: 1,
			},
			want:    1024000000,
			wantErr: false,
		},
		{
			args: args{
				memValue: "1Gi",
				gmemUnit: 1024,
			},
			want:    1,
			wantErr: false,
		},
		{
			args: args{
				memValue: "1G",
				gmemUnit: 1,
			},
			want:    1000000000,
			wantErr: false,
		},
		{
			args: args{
				memValue: "100Gi",
				gmemUnit: 1024,
			},
			want:    100,
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			quantity := resource.MustParse(tt.args.memValue)
			_, err := HandleMemValue(&quantity, tt.args.gmemUnit)
			if (err != nil) != tt.wantErr {
				t.Errorf("handleMemValue() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if quantity.Value() != tt.want {
				t.Errorf("handleMemValue() memvalue = %v got = %v, want %v", tt.args.memValue, quantity.Value(), tt.want)
			}
		})
	}
}
