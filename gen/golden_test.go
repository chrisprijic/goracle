package gen_test

import (
	"fmt"
	"iter"
	"math"
	"math/big"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/internal/data"
)

type parcel struct {
	Tags  []string
	Size  int8
	Fast  *bool
	Count uint16
}

// walk draws from a, then takes up to three shrink steps, choosing a child
// by the seed and the step. It prints the drawn value, the path it took and
// the value it reached.
func walk[T any](a gen.Arbitrary[T]) func(seed uint64, i int) string {
	return func(seed uint64, i int) string {
		tree := a.Draw(stream(seed, i), i)
		drawn := encode(tree.Value())
		var path []int
		for step := range 3 {
			kids := slices.Collect(tree.Shrinks())
			if len(kids) == 0 {
				break
			}
			k := (int(seed) + 7*step) % len(kids)
			tree, path = kids[k], append(path, k)
		}
		return fmt.Sprint(drawn, " ", path, " ", encode(tree.Value()))
	}
}

func encode[T any](v T) string {
	b, err := data.EncodeTyped(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// A saved seed and path name a value only while every generator draws and
// shrinks as it did when the replay was saved. Each generator draws at four
// seeds and indexes, under three edge biases, walks three steps from each
// draw, and must reach the paths and values recorded here.
func TestSavedPathsKeepTheirValues(t *testing.T) {
	draws := []struct {
		seed uint64
		i    int
	}{{1, 0}, {2, 5}, {3, 50}, {4, 500}}
	for _, c := range []struct {
		name string
		walk func(uint64, int) string
		want []string
	}{
		{"Integer", walk(gen.Integer(-1000, 1000)), []string{
			`-822 [1 0 1] -155`,
			`-961 [2 2 0] -676`,
			`999 [3 4 1] 871`,
			`323 [4 3 0] 301`,
		}},
		{"Integer int8", walk(gen.Integer[int8](-128, 127)), []string{
			`-42 [1 0 0] -6`,
			`22 [2 1 0] 15`,
			`126 [3 2 0] 108`,
			`90 [4 1 0] 83`,
		}},
		{"Integer uint64", walk(gen.Integer[uint64](0, 1<<64-1)), []string{
			`1643822163114873686 [1 8 15] 820305761981410949`,
			`368241725416910998 [2 9 16] 276091390611785223`,
			`18446744073709551603 [3 10 17] 16139775160294047734`,
			`12196805936441609434 [4 11 18] 11434319456570014663`,
		}},
		{"Bool", walk(gen.Bool()), []string{
			`true [0] false`,
			`true [0] false`,
			`false [] false`,
			`false [] false`,
		}},
		{"ConstantFrom", walk(gen.ConstantFrom("a", "b", "c", "d")), []string{
			`"d" [0] "a"`,
			`"d" [0] "a"`,
			`"c" [0] "a"`,
			`"c" [0] "a"`,
		}},
		{"Slice", walk(gen.Slice(gen.Integer(0, 99), 0, 12)), []string{
			`[71] [1 0] []`,
			`[] [] []`,
			`[1,52,4,41,0,5,50,95,88,46,41] [3 10 17] [3,41,0,50,95,88,46,41]`,
			`[38,30,69,93,51,8,91,23] [4 11 18] [29,30,26,8,91,23]`,
		}},
		{"Slice fixed", walk(gen.Slice(gen.Integer(-5, 5), 3, 3)), []string{
			`[3,2,-2] [1 3 0] [1,2,0]`,
			`[0,3,1] [2 1 0] [0,1,0]`,
			`[4,-5,0] [3 1 0] [1,0,0]`,
			`[-1,2,0] [1 0] [0,0,0]`,
		}},
		{"String", walk(gen.String(gen.Integer[rune]('a', 'z'), 0, 8)), []string{
			`"" [] ""`,
			`"" [] ""`,
			`"anckadn" [3 10 17] "hckaan"`,
			`"khsyn" [4 11 18] "kayk"`,
		}},
		{"Ptr", walk(gen.Ptr(gen.Integer(0, 50))), []string{
			`45 [1 0] null`,
			`3 [2 1 0] null`,
			`43 [3 2 1] 30`,
			`19 [4 1 0] null`,
		}},
		{"OneOf", walk(gen.OneOf(gen.Integer(100, 200), gen.Integer(-50, -10))), []string{
			`-50 [1 0 0] -15`,
			`-12 [0] -10`,
			`186 [3 1 0] 173`,
			`139 [4 0 0] 135`,
		}},
		{"Filter", walk(gen.Filter(gen.Integer(0, 100), func(v int) bool { return v%3 == 0 })), []string{
			`9 [0] 0`,
			`57 [0] 0`,
			`99 [3 0] 90`,
			`66 [0] 0`,
		}},
		{"Map", walk(gen.Map(gen.Slice(gen.Integer(0, 9), 0, 6), func(v []int) int { return len(v) })), []string{
			`0 [] 0`,
			`0 [] 0`,
			`5 [3 10 4] 3`,
			`4 [4 11 8] 3`,
		}},
		{"Chain", walk(gen.Chain(gen.Integer(1, 4), func(n int) gen.Arbitrary[[]int] {
			return gen.Slice(gen.Integer(0, 20), n, n)
		})), []string{
			`[3,1,14] [1 0 1] [2]`,
			`[15,5,17] [2 1 4] [0,3,15]`,
			`[9,0,0,0] [3 0 0] [2,0,0,0]`,
			`[4,4,20] [4 2 4] [3,2,15]`,
		}},
		{"Float", walk(gen.Float(math.Inf(-1), math.Inf(1))), []string{
			`-2.8139414897718746e+198 [1 8 15] -5.483329813644975e+106`,
			`-4.735540703586259e+283 [2 9 16] -3.413580640478184e+216`,
			`1.7976931348623155e+308 [3 10 17] 4.448197913186804e+271`,
			`5.089792625846704e-110 [4 0] 0`,
		}},
		{"Float float32", walk(gen.Float[float32](-1.5, 100)), []string{
			`-1.4737326e-7 [1 0] 0`,
			`-0.040267494 [2 1 0] 0`,
			`99.99997 [3 1 0] 84`,
			`2.2994792e-25 [4 2 0] 0`,
		}},
		{"UniqueSlice", walk(gen.UniqueSlice(gen.Integer(0, 9), func(v int) int { return v }, 2, 8)), []string{
			`[7,0] [1 0 0] [4,0]`,
			`[0,5] [0 0 0] [0,1]`,
			`[0,5,2,4,1,9,8] [3 10 7] [0,5,1,4,7]`,
			`[3,6,9,5,0,2] [4 11 7] [6,7,5,0,1]`,
		}},
		{"MapOf", walk(gen.MapOf(gen.String(gen.Integer[rune]('a', 'c'), 1, 2), gen.Integer(-9, 9), 0, 6)), []string{
			`{} [] {}`,
			`{} [] {}`,
			`{"a":7,"ab":-2,"b":-8,"ba":0,"c":-7} [3 10 17] {"a":7,"ab":-1,"ba":0,"c":-6}`,
			`{"a":4,"b":6,"ba":8,"cb":-2} [4 11 5] {"a":2,"ab":-2,"b":6}`,
		}},
		{"Struct", walk(gen.Struct(
			gen.Field(func(p *parcel) *[]string { return &p.Tags }, gen.Slice(gen.String(gen.Integer[rune]('a', 'f'), 0, 3), 0, 4)),
			gen.Field(func(p *parcel) *int8 { return &p.Size }, gen.Integer[int8](-10, 10)),
			gen.Field(func(p *parcel) **bool { return &p.Fast }, gen.Ptr(gen.Bool())),
			gen.Field(func(p *parcel) *uint16 { return &p.Count }, gen.Integer[uint16](0, 1000)),
		)), []string{
			`{"Tags":[],"Size":1,"Fast":false,"Count":1} [1 0 0] {"Tags":[],"Size":0,"Fast":null,"Count":0}`,
			`{"Tags":[],"Size":-1,"Fast":true,"Count":5} [2 4 1] {"Tags":[],"Size":-1,"Fast":null,"Count":4}`,
			`{"Tags":["dd","ca","d",""],"Size":8,"Fast":false,"Count":415} [3 10 17] {"Tags":["ca","a",""],"Size":8,"Fast":false,"Count":312}`,
			`{"Tags":["be","d",""],"Size":-6,"Fast":true,"Count":768} [4 11 18] {"Tags":["","d",""],"Size":-6,"Fast":false,"Count":762}`,
		}},
		{"Recursive", walk(nodes(2, 3)), []string{
			`{"Value":6,"Kids":[{"Value":1,"Kids":null}]} [1 0 0] {"Value":0,"Kids":null}`,
			`{"Value":3,"Kids":null} [0] {"Value":0,"Kids":null}`,
			`{"Value":8,"Kids":null} [3 0 2] {"Value":5,"Kids":null}`,
			`{"Value":3,"Kids":[{"Value":5,"Kids":[{"Value":2,"Kids":null}]},{"Value":8,"Kids":null},{"Value":7,"Kids":[{"Value":2,"Kids":null},{"Value":8,"Kids":null}]}]} [4 11 18] {"Value":2,"Kids":[{"Value":4,"Kids":[{"Value":2,"Kids":null}]},{"Value":8,"Kids":null},{"Value":0,"Kids":[{"Value":2,"Kids":null},{"Value":8,"Kids":null}]}]}`,
		}},
		{"Commands", func(seed uint64, i int) string {
			return walk(gen.Map(budgetSteps(8), func(v []command) string { return fmt.Sprint(v) }))(seed, i)
		}, []string{
			`"[]" [] "[]"`,
			`"[]" [] "[]"`,
			`"[deposit(4) withdraw(1) deposit(75) withdraw(75) withdraw(3) deposit(67) deposit(25)]" [3 10 17] "[deposit(66) deposit(67) deposit(22)]"`,
			`"[deposit(24) withdraw(17) deposit(71) deposit(77) withdraw(56)]" [4 11 18] "[deposit(23) deposit(71) deposit(68) withdraw(56)]"`,
		}},
		{"OneOf weighted", walk(gen.OneOf(gen.Integer(100, 200), gen.Weight(3, gen.Integer(-50, -10)), gen.Weight(2, gen.Constant(0)))), []string{
			`-50 [1 0 0] -15`,
			`-12 [0] -10`,
			`-16 [0] -10`,
			`0 [] 0`,
		}},
		{"StringMatching", walk(gen.StringMatching(regexp.MustCompile(`v(\d+\.){1,2}[a-f]*$|^(?i)ox.$`), 16)), []string{
			`"OX\"" [1 0] "OX "`,
			`"OXR" [2 0 0] "OX="`,
			`"\u0026XWfGv79.cc" [3 10 17] "QWUGv79.cc"`,
			`"(vv4.defbbda" [4 11 18] "$uv4.defbbd"`,
		}},
		{"StringMatching nested", walk(gen.StringMatching(regexp.MustCompile(`^((a*b)*c?)*$`), 30)), []string{
			`"" [] ""`,
			`"bbbbaabbbabbabbabcbbabbb" [2 9 16] "bbbaabbbababbabc"`,
			`"cccccccbcccbbcccccccbbbccbc" [3 10 17] "cccbbcccccbbbccbc"`,
			`"bbbcbcbbbcbbabbbbbbabcbc" [4 11 18] "bbcbcabbbbabcbc"`,
		}},
		{"Rune", walk(gen.Rune()), []string{
			`101146 [1 8 3] 49447`,
			`22199 [2 9 0] 16643`,
			`1114108 [3 10 5] 975033`,
			`737333 [4 11 0] 691362`,
		}},
		{"Commands weighted", func(seed uint64, i int) string {
			steps := gen.Commands(0, 8, gen.StructOf[deposit](gen.Integer(1, 100)), gen.Weight(4, gen.StructOf[withdraw](gen.Integer(1, 100))))
			return walk(gen.Map(steps, func(v []command) string { return fmt.Sprint(v) }))(seed, i)
		}, []string{
			`"[]" [] "[]"`,
			`"[]" [] "[]"`,
			`"[deposit(80) withdraw(48) withdraw(1) withdraw(8) deposit(7) deposit(26) withdraw(38)]" [3 10 3] "[deposit(1) deposit(25)]"`,
			`"[deposit(60) deposit(71) deposit(55) withdraw(38) withdraw(89)]" [4 11 18] "[deposit(60) deposit(28) withdraw(36)]"`,
		}},
		{"Subset", walk(gen.Subset([]int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}, 2, 8)), []string{
			`[5,6] [] [5,6]`,
			`[6,9] [] [6,9]`,
			`[1,4,5,7] [3 1] [1,7]`,
			`[0,1,4,5,7,9] [4 5 0] [5,7]`,
		}},
		{"Shuffle", walk(gen.Shuffle([]int{0, 1, 2, 3, 4, 5, 6, 7}, 5, 8)), []string{
			`[6,3,1,5,7,4,0] [1 1 0] [0,3,4,6,7]`,
			`[7,5,4,1,6,2,3] [2 2 1] [1,4,7,5,3]`,
			`[6,1,5,7,2] [3 4 2] [1,5,6,2,7]`,
			`[3,1,0,6,5,4,7] [4 11 6] [0,3,4,5,6,7]`,
		}},
		{"LimitShrink", walk(gen.LimitShrink(gen.Slice(gen.Integer(0, 99), 0, 12), 9)), []string{
			`[71] [1 0] []`,
			`[] [] []`,
			`[1,52,4,41,0,5,50,95,88,46,41] [3 0] []`,
			`[38,30,69,93,51,8,91,23] [4 3] [30,51,8,91,23]`,
		}},
		{"NoShrink", walk(gen.StructOf[deposit](gen.NoShrink(gen.Integer(0, 99)))), []string{
			`{"Amount":8} [] {"Amount":8}`,
			`{"Amount":1} [] {"Amount":1}`,
			`{"Amount":98} [] {"Amount":98}`,
			`{"Amount":66} [] {"Amount":66}`,
		}},
		{"NoBias", walk(gen.NoBias(gen.Slice(gen.Integer(0, 99), 0, 12))), []string{
			`[8,71,2,70,55,81,59] [1 8 15] [35,49,81,59]`,
			`[1,3] [2 1 0] []`,
			`[74,85] [3 0] []`,
			`[66,38,30,69,93,51,8,91,23] [4 11 18] [33,34,93,51,8,91,23]`,
		}},
		{"Base64String", walk(gen.Base64String(0, 24)), []string{
			`"8g==" [1 0] ""`,
			`"" [] ""`,
			`"qr8CZAQFEMx89r/9BdbT/g==" [3 10 17] "BAUQfPa//QXW/g=="`,
			`"qsf6sapg6WQmr4ua" [4 11 18] "lcf66Savi5o="`,
		}},
		{"MixedCase", walk(gen.MixedCase(gen.String(gen.Integer('a', 'z'), 0, 9))), []string{
			`"" [] ""`,
			`"" [] ""`,
			`"ANCKaDny" [3 10 17] "BKaDHY"`,
			`"kHSynC" [4 11 18] "JSxnC"`,
		}},
		{"UUID", walk(gen.UUID(4, 7)), []string{
			`"4a605356-0014-4000-bfff-fff3d284df9c" [1 8 15] "251d9185-0014-4000-bfff-fff3d284df9c"`,
			`"f2f3b096-000b-4000-8000-0012cb243025" [2 9 16] "b627952f-000b-4000-8000-0012cb243025"`,
			`"fffffff3-a7aa-4756-b01e-aebf00000002" [3 10 17] "dffbfff5-a7aa-4756-b01e-aebf00000002"`,
			`"b3fa4cda-2ec7-4b4e-bd86-78b1a07c4d60" [4 11 18] "a8b9f413-68ef-49e4-bd86-78b1a07c4d60"`,
		}},
		{"ULID", walk(gen.ULID()), []string{
			`"07HH560MTP0000000WZZZZZZZF" [1 8 15] "03RH11QBM50000000WZZZZZZZF"`,
			`"21WQSF7C4P0000000G0000000R" [2 9 16] "1HD1BXB1G70000000G0000000R"`,
			`"7ZZZZZZZZRC5KND9XANMR1XBNZ" [3 10 17] "6ZZFZZXZZTC5KND9XANMR1XBNZ"`,
			`"62C2SZMK6TA8NMWBP762YRCY5H" [4 11 18] "5P77K5KPY7A8NMWBP762YRCY5H"`,
		}},
		{"IPv4", walk(gen.IPv4()), []string{
			`"248.6.4.2" [1 8 3] "117.5.4.2"`,
			`"7.126.8.37" [2 9 0] "5.126.4.37"`,
			`"115.170.191.2" [3 10 3] "101.168.191.2"`,
			`"170.250.170.252" [4 11 18] "160.250.0.251"`,
		}},
		{"IPv4Extended", walk(gen.IPv4Extended()), []string{
			`"12" [1 0 0] "2"`,
			`"19" [2 1 0] "13"`,
			`"0xe9.2010815" [3 10 17] "0xaf.1885110"`,
			`"0307.0x2b23aa" [4 11 18] "0257.0x29ca83"`,
		}},
		{"IPv6", walk(gen.IPv6()), []string{
			`"::c:8b3:6a6" [1 8 15] "::6:6b3:66"`,
			`"::e187:3:c336:0:2d:f:f8" [2 9 16] "::e47:3:336:0:2d:f:f8"`,
			`"::1f8:74c:50:8:6d:253.5.214.211" [3 10 17] "::1f:74:00:8:6d:253.5.214.211"`,
			`"a1a0:46::106.7.92.155" [4 11 18] "190:46::53.7.92.155"`,
		}},
		{"Domain", walk(gen.Domain()), []string{
			`"azu3vlesc.uvo" [1 8 15] "aleac.uvo"`,
			`"t.jp" [2 9 2] "p.ao"`,
			`"u.v.kcf" [3 10 2] "f.v.cf"`,
			`"lz8sd.mu" [4 11 18] "l0sc.mu"`,
		}},
		{"EmailAddress", walk(gen.EmailAddress()), []string{
			`"b$4-6qh1@3r5.ewd" [1 8 15] "a6ih1@3r5.ewd"`,
			`"3@wku41.xdb" [2 9 16] "w@wka4.xdb"`,
			`"!m}n0{yv?w.xwt_70zz!_j.%d_b9.z~ymr1tu{z.k+as97jlc.j5!0$lk4e=@z.eqn.xvu" [3 10 17] "sm}nyv?w.xwt_70zz!_j.%d_b9.z~ymr1tu{z@z.eqn.xvu"`,
			`"q${2e.m0-l*zwl+=9.~rn6ju$g*.4%u_i^.-j\u0026n.0.3=z\u0026xubv8.ba%@qwnd1ba.xk" [4 11 18] "^2e.~rn6ju$g*.4%u_i^.-j\u0026n.0.3=z\u0026xubv8.ba%@qwnd1ba.xk"`,
		}},
		{"WebURL", walk(gen.WebURL(everything)), []string{
			`"https://[c:8b3:6a6:7712:0:8609:7:f829]/N//q/N//%F3%A1%99%B9/b?7_#Ol*Ye8" [1 8 15] "https://[0:7b3:6a:7712:0:8609:7:f829]/N//q/N//%F3%A1%99%B9/b?7_#Ol*Ye8"`,
			`"https://mwku41wary.wa23fmgc6gc.ze:13?NsOnnZgl3\u0026" [2 9 16] "https://wku41war.ze:13?NsOnnZgl3\u0026"`,
			`"http://SfTGqc6@[::6d:b51d:6:0e47]:15?/:=.e=#:M" [3 10 17] "http://HfO6@[::6d:b51d:6:0e47]:15?/:=.e=#:M"`,
			`"http://*g%F1%80%8A%9D@[c5f:ca:99c5:a9ee:b::9]:13527#IGc$e,dgN" [4 11 18] "http://*a@[c5f:ca:99c5:a9ee::9]:13527#IGc$e,dgN"`,
		}},
		{"WebPath", walk(gen.WebPath()), []string{
			`"" [] ""`,
			`"///7" [2 9 1] "/6"`,
			`"/SfUHqc6" [3 10 17] "/HfP6"`,
			`"" [] ""`,
		}},
		{"WebSegment", walk(gen.WebSegment()), []string{
			`"" [] ""`,
			`"" [] ""`,
			`"dUieNOKi%E1%B7%97" [3 10 17] "aeLOKi%E1%B7%97"`,
			`"y+h%F1%80%8A%9D.8F" [4 11 18] "sh%F0%BC%8B%B4.8F"`,
		}},
		{"JSONValue", walk(gen.JSONValue(3)), []string{
			`[[],[-1.7976931348623153e+308,"C",1.1096511133011066e+32,1.7976931348623145e+308,5.4e-323]] [1 8 15] ["?",1.1096511133011066e+32,1.7976931348623145e+308,5.4e-323]`,
			"[{\"Kt%\\\"% \":\"m\",\"s\":\"$[IM1Q\",\"za)[odxPR\":{\"\":\"7\",\"-l`H\":3.9317546170494006e-233,\"\\u003e\":-4.3954325393457105e+215,\"I\":\"KL[1[`\",\"lP\":false}},{\"$~#!+|w\":true}] [2] []",
			`[true,"fG*3+\"",false,5.290636073997509e+249] [3 10 17] 3.074480581648192e+249`,
			`[false] [0] false`,
		}},
		{"JSON", walk(gen.JSON(3)), []string{
			`"[[],[-1.7976931348623153e+308,\"C\",1.1096511133011066e+32,1.7976931348623145e+308,5.4e-323]]" [1 8 15] "[\"?\",1.1096511133011066e+32,1.7976931348623145e+308,5.4e-323]"`,
			"\"[{\\\"Kt%\\\\\\\"% \\\":\\\"m\\\",\\\"s\\\":\\\"$[IM1Q\\\",\\\"za)[odxPR\\\":{\\\"\\\":\\\"7\\\",\\\"-l`H\\\":3.9317546170494006e-233,\\\"\\u003e\\\":-4.3954325393457105e+215,\\\"I\\\":\\\"KL[1[`\\\",\\\"lP\\\":false}},{\\\"$~#!+|w\\\":true}]\" [2] \"[]\"",
			`"[true,\"fG*3+\\\"\",false,5.290636073997509e+249]" [3 10 17] "3.074480581648192e+249"`,
			`"[false]" [0] "false"`,
		}},
		{"BigInt", walk(gen.Map(gen.BigInt(number("-1000000000000000000000"), number("1000000000000000000000")), (*big.Int).String)), []string{
			`"-789590763121296168101" [1 8 15] "-394024285065218204819"`,
			`"-952865059146635392252" [2 9 16] "-714416159514046342367"`,
			`"1000000000000000000000" [3 10 17] "874938964610919356347"`,
			`"561191159864526007601" [4 11 18] "526108149259128207238"`,
		}},
		{"Date", walk(gen.Map(gen.Date(time.Unix(-1e9, 0), time.Unix(4e9, 0)), func(d time.Time) string { return d.Format(time.RFC3339Nano) })), []string{
			`"1964-05-10T18:51:21.557436843Z" [1 8 15] "1967-03-09T09:44:18.391866666Z"`,
			`"1944-02-23T22:54:22.708455499Z" [2 9 16] "1950-08-14T00:30:37.793537759Z"`,
			`"2096-10-02T07:06:39.999999981Z" [3 10 17] "2080-11-25T10:24:18.443677411Z"`,
			`"2052-02-27T02:20:25.819464405Z" [4 11 18] "2047-01-08T04:42:18.991959479Z"`,
		}},
		{"Func", walk(gen.Map(gen.Func[int](gen.Integer(0, 99)), func(f func(int) int) []int { return []int{f(0), f(1), f(2), f(3), f(4)} })), []string{
			`[71,71,71,71,71] [1 1 0] [18,18,18,18,18]`,
			`[3,3,3,3,3] [0] [0,0,0,0,0]`,
			`[46,1,0,50,41] [3 10 17] [95,50,41,4,46]`,
			`[38,8,30,69,23] [4 11 18] [93,91,51,91,8]`,
		}},
		{"CompareFunc", walk(gen.Map(gen.CompareFunc[int](), func(f func(a, b int) int) []int { return []int{f(0, 1), f(1, 2), f(2, 3), f(3, 4)} })), []string{
			`[1,-1,1,1] [] [1,-1,1,1]`,
			`[1,-1,-1,1] [] [1,-1,-1,1]`,
			`[1,1,-1,1] [] [1,1,-1,1]`,
			`[1,-1,1,-1] [] [1,-1,1,-1]`,
		}},
		{"InfiniteStream", walk(gen.Map(gen.InfiniteStream(gen.Integer(0, 99)), func(s iter.Seq[int]) []int { return take(s, 6) })), []string{
			`[26,69,49,37,81,20] [] [26,69,49,37,81,20]`,
			`[31,19,63,80,97,8] [] [31,19,63,80,97,8]`,
			`[62,18,4,4,3,6] [] [62,18,4,4,3,6]`,
			`[97,37,38,25,57,23] [] [97,37,38,25,57,23]`,
		}},
		{"Lorem", walk(gen.Lorem(8)), []string{
			`"lorem eu eu sed nec pellentesque nulla" [1 8 7] "sed nec adipiscing adipiscing"`,
			`"varius tempus nibh sodales mauris ipsum aenean" [2 0 0] "risus"`,
			`"ipsum praesent id sapien" [3 4 2] "ipsum sapien"`,
			`"semper felis nec" [4 5 3] "risus felis"`,
		}},
		{"LoremSentences", walk(gen.LoremSentences(3)), []string{
			`"Tellus, integer mi ut, iaculis, sem aliquam, rhoncus iaculis." [1 8 3] "Sem aliquam, rhoncus iaculis."`,
			`"Erat." [0] "Ipsum."`,
			`"Praesent. Fermentum consequat dignissim sapien ut felis metus et. Lacus risus rutrum integer pellentesque." [3 10 17] "Praesent. Fermentum consequat dignissim sapien lorem metus et."`,
			`"Suscipit enim placerat vestibulum sed. Amet lectus, in felis massa, amet, suscipit feugiat, egestas fermentum." [4 11 18] "Suscipit enim sed. Amet lectus, in felis egestas."`,
		}},
		{"Clone", walk(gen.Clone(gen.Slice(gen.Integer(0, 99), 0, 4), 2)), []string{
			`[[35,27,13,35],[35,27,13,35]] [1 8 4] [[7,18],[7,18]]`,
			`[[],[]] [] [[],[]]`,
			`[[52,33],[52,33]] [3 1 3] [[25],[25]]`,
			`[[54,51],[54,51]] [4 11 2] [[27],[27]]`,
		}},
		{"Build", walk(gen.Build(rising)), []string{
			`[9,11,13,21] [1 8 3] [5,11,12]`,
			`[2,8,10,10,13] [2 1 0] [0]`,
			`[3,6,8] [3 0 1] [0,0]`,
			`[5] [1 0 0] [1]`,
		}},
		{"PrintableRune", walk(gen.String(gen.PrintableRune(), 0, 8)), []string{
			`"" [] ""`,
			`"" [] ""`,
			`"ぁ₿¨⇢ऊΓ^" [3 10 17] "Ȓ ⇢ऊΓ^"`,
			`"بゑ‒𝟙‣" [4 11 18] "Ѷฦ𝟙‣"`,
		}},
		{"Derive", walk(gen.Derive[parcel]()), []string{
			`{"Tags":[],"Size":2,"Fast":false,"Count":12} [1 2 1] {"Tags":[],"Size":1,"Fast":null,"Count":0}`,
			`{"Tags":[],"Size":-2,"Fast":true,"Count":5} [2 4 1] {"Tags":[],"Size":-1,"Fast":null,"Count":4}`,
			`{"Tags":["","¨⇢ऊΓ^","‡🌐𝟸ทऊ😩\u0026","ワピئφןऊ","₺√₶"],"Size":-111,"Fast":true,"Count":12831} [3 10 17] {"Tags":["“ऊΓ^","‡🌐𝟸ทऊ😩\u0026","ワピئφןऊ","₺√₶"],"Size":-111,"Fast":true,"Count":12831}`,
			`{"Tags":["ע🌐øθ","Ξดφ젋ヺז↢س","パ"],"Size":123,"Fast":true,"Count":7} [4 11 18] {"Tags":["","ङφ젋ヺז↢س","パ"],"Size":123,"Fast":true,"Count":7}`,
		}},
	} {
		for k, d := range draws {
			got := c.walk(d.seed, d.i)
			if got != c.want[k] {
				t.Errorf("%s at seed %d, draw %d: got %s, saved %s", c.name, d.seed, d.i, got, c.want[k])
			}
		}
	}
}
